// Package acp implements a stdio JSON-RPC 2.0 app-server so external editors
// and clients can drive the agent (one JSON message per line).
package acp

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"sync"

	"github.com/nemuio-o/createcode/internal/agent"
	"github.com/nemuio-o/createcode/internal/approval"
	"github.com/nemuio-o/createcode/internal/core"
	"github.com/nemuio-o/createcode/internal/tool"
)

// JSON-RPC error codes used by the server.
const (
	CodeParseError     = -32700
	CodeInvalidRequest = -32600
	CodeMethodNotFound = -32601
	CodeInvalidParams  = -32602
)

// Options configures a Server. ClientFactory and Client are alternatives: the
// factory wins and lets each workspace resolve its own provider settings.
type Options struct {
	Client        agent.Completer
	ClientFactory func(cwd string) agent.Completer
	// BudgetFactory resolves the token and step limits for a session workspace.
	// When nil, BudgetTokens and MaxSteps are used as fixed server defaults.
	BudgetFactory func(cwd string) (tokens, steps int)
	Model         string
	System        func(*tool.Workspace) string
	Registry      func(*tool.Workspace) *tool.Registry
	Approver      func(*tool.Workspace) approval.Approver
	In            io.Reader
	Out           io.Writer
	Err           io.Writer
	BudgetTokens  int
	MaxSteps      int
	Retries       int
	// RetriesConfigured distinguishes an explicit zero from the automatic
	// task-size default for callers that want to disable retries.
	RetriesConfigured bool
}

// Update is the body of a session/update notification.
type Update struct {
	Type       string `json:"type"`
	Role       string `json:"role,omitempty"`
	Text       string `json:"text,omitempty"`
	Name       string `json:"name,omitempty"`
	Status     string `json:"status,omitempty"`
	Arguments  string `json:"arguments,omitempty"`
	Output     string `json:"output,omitempty"`
	IsError    bool   `json:"isError,omitempty"`
	StopReason string `json:"stopReason,omitempty"`
	Error      string `json:"error,omitempty"`
}

type request struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type response struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  any             `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

type session struct {
	id           string
	cwd          string
	model        string
	budgetTokens int
	maxSteps     int
	ag           *agent.Agent

	mu       sync.Mutex
	inflight bool
	cancel   context.CancelFunc
}

func (s *session) begin(cancel context.CancelFunc) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.inflight {
		return false
	}
	s.inflight = true
	s.cancel = cancel
	return true
}

func (s *session) end() {
	s.mu.Lock()
	s.inflight = false
	s.cancel = nil
	s.mu.Unlock()
}

func (s *session) abort() {
	s.mu.Lock()
	cancel := s.cancel
	s.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

func (s *session) running() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.inflight
}

// Server serves one JSON-RPC request or notification per input line. Writes to
// Out are serialized so concurrent sessions cannot interleave messages.
type Server struct {
	opts Options

	mu       sync.Mutex
	sessions map[string]*session

	wmu sync.Mutex
	wg  sync.WaitGroup
}

// New creates a server. Unset In/Out/Err default to the process standard
// streams; stdout is reserved for JSON-RPC.
func New(opts Options) *Server {
	if opts.In == nil {
		opts.In = os.Stdin
	}
	if opts.Out == nil {
		opts.Out = os.Stdout
	}
	if opts.Err == nil {
		opts.Err = os.Stderr
	}
	return &Server{opts: opts, sessions: map[string]*session{}}
}

// Serve reads messages until EOF or ctx cancellation. In-flight prompts are
// cancelled before it returns.
func (s *Server) Serve(ctx context.Context) error {
	type readResult struct {
		line string
		err  error
		done bool
	}
	lines := make(chan readResult)
	go func() {
		sc := bufio.NewScanner(s.opts.In)
		sc.Buffer(make([]byte, 0, 64*1024), 8*1024*1024)
		for sc.Scan() {
			lines <- readResult{line: sc.Text()}
		}
		lines <- readResult{err: sc.Err(), done: true}
	}()

	for {
		select {
		case <-ctx.Done():
			s.cancelAll()
			s.wg.Wait()
			return ctx.Err()
		case r := <-lines:
			if r.done {
				s.cancelAll()
				s.wg.Wait()
				return r.err
			}
			s.accept(ctx, r.line)
		}
	}
}

func (s *Server) accept(ctx context.Context, line string) {
	line = strings.TrimSpace(line)
	if line == "" {
		return
	}
	if !strings.HasPrefix(line, "{") {
		s.writeError(nil, CodeParseError, "parse error")
		return
	}
	var req request
	if err := json.Unmarshal([]byte(line), &req); err != nil {
		s.writeError(nil, CodeParseError, "parse error")
		return
	}
	if req.Method == "" {
		s.fail(req, CodeInvalidRequest, "invalid request")
		return
	}
	// Prompts run concurrently with the read loop so session/cancel can arrive
	// while a prompt is in flight. Every other method is handled in order, so a
	// session/new seen before session/list is already registered.
	if req.Method == "session/prompt" {
		s.wg.Add(1)
		go func() {
			defer s.wg.Done()
			s.dispatch(ctx, req)
		}()
		return
	}
	s.dispatch(ctx, req)
}

func (s *Server) dispatch(ctx context.Context, req request) {
	switch req.Method {
	case "initialize":
		s.writeResult(req.ID, map[string]any{
			"protocolVersion": "1",
			"capabilities": map[string]any{
				"prompt":   true,
				"cancel":   true,
				"sessions": true,
			},
		})
	case "session/new":
		s.handleNew(req)
	case "session/prompt":
		s.handlePrompt(ctx, req)
	case "session/cancel":
		s.handleCancel(req)
	case "session/list":
		s.handleList(req)
	default:
		s.fail(req, CodeMethodNotFound, "method not found: "+req.Method)
	}
}

func (s *Server) handleNew(req request) {
	var params struct {
		CWD   string `json:"cwd"`
		Model string `json:"model"`
	}
	if err := json.Unmarshal(req.Params, &params); err != nil {
		s.fail(req, CodeInvalidParams, "invalid params: "+err.Error())
		return
	}
	params.CWD = strings.TrimSpace(params.CWD)
	if params.CWD == "" {
		s.fail(req, CodeInvalidParams, "invalid params: cwd is required")
		return
	}
	info, err := os.Stat(params.CWD)
	if err != nil || !info.IsDir() {
		s.fail(req, CodeInvalidParams, "invalid params: cwd is not a directory")
		return
	}
	sess, err := s.newSession(params.CWD, params.Model)
	if err != nil {
		s.fail(req, CodeInvalidParams, err.Error())
		return
	}
	s.mu.Lock()
	s.sessions[sess.id] = sess
	s.mu.Unlock()
	s.writeResult(req.ID, map[string]any{"sessionId": sess.id})
}

func (s *Server) newSession(cwd, model string) (*session, error) {
	ws, err := tool.NewWorkspace(cwd)
	if err != nil {
		return nil, fmt.Errorf("invalid params: %w", err)
	}
	client := s.opts.Client
	if s.opts.ClientFactory != nil {
		client = s.opts.ClientFactory(cwd)
	}
	if client == nil {
		return nil, errors.New("no provider client configured")
	}
	if strings.TrimSpace(model) == "" {
		model = s.opts.Model
	}
	registry := tool.DefaultRegistry(ws)
	if s.opts.Registry != nil {
		registry = s.opts.Registry(ws)
	}
	var approver approval.Approver = approval.Auto{}
	if s.opts.Approver != nil {
		approver = s.opts.Approver(ws)
	}
	system := ""
	if s.opts.System != nil {
		system = s.opts.System(ws)
	}
	id, err := newSessionID()
	if err != nil {
		return nil, err
	}
	tokenBudget, maxSteps := s.opts.BudgetTokens, s.opts.MaxSteps
	if s.opts.BudgetFactory != nil {
		tokenBudget, maxSteps = s.opts.BudgetFactory(ws.Root)
	}
	sess := &session{id: id, cwd: ws.Root, model: model, budgetTokens: tokenBudget, maxSteps: maxSteps}
	ag := core.NewAgent(core.AgentOptions{
		Client:       client,
		Model:        model,
		System:       system,
		Registry:     registry,
		Approver:     approver,
		BudgetTokens: tokenBudget,
		BudgetSteps:  maxSteps,
		Retries:      s.opts.Retries,
	})
	ag.SetHooks(sessionHooks{srv: s, sessionID: id})
	sess.ag = ag
	return sess, nil
}

func (s *Server) handlePrompt(ctx context.Context, req request) {
	var params struct {
		SessionID string `json:"sessionId"`
		Content   []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"content"`
	}
	if err := json.Unmarshal(req.Params, &params); err != nil {
		s.fail(req, CodeInvalidParams, "invalid params: "+err.Error())
		return
	}
	sess := s.lookup(params.SessionID)
	if sess == nil {
		s.fail(req, CodeInvalidParams, "invalid params: unknown sessionId")
		return
	}
	text, ok := promptText(params.Content)
	if !ok {
		s.fail(req, CodeInvalidParams, "invalid params: content must contain text")
		return
	}

	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	if !sess.begin(cancel) {
		s.fail(req, CodeInvalidParams, "invalid params: session is already running")
		return
	}
	defer sess.end()

	s.applyTaskStrategy(sess, text)
	reply, err := sess.ag.Run(runCtx, text)
	reason := stopReason(runCtx, sess.ag.StopReason(), err)
	if reply != "" {
		s.emit(sess.id, Update{Type: "message", Role: "assistant", Text: reply})
	}
	done := Update{Type: "done", StopReason: reason}
	if err != nil {
		done.Error = err.Error()
	}
	s.emit(sess.id, done)

	result := map[string]any{"stopReason": reason}
	if err != nil {
		result["error"] = err.Error()
	}
	s.writeResult(req.ID, result)
}

// applyTaskStrategy selects deterministic defaults for this prompt while
// preserving explicit ACP step and retry limits when supplied.
func (s *Server) applyTaskStrategy(sess *session, prompt string) {
	sess.ag.ApplyStrategy(agent.ResolveStrategy(prompt, agent.SizeAuto))
	sess.ag.SetMaxSteps(sess.maxSteps)
	if s.opts.RetriesConfigured || s.opts.Retries > 0 {
		sess.ag.SetRetries(s.opts.Retries)
	}
}

func (s *Server) handleCancel(req request) {
	var params struct {
		SessionID string `json:"sessionId"`
	}
	if err := json.Unmarshal(req.Params, &params); err != nil {
		s.fail(req, CodeInvalidParams, "invalid params: "+err.Error())
		return
	}
	sess := s.lookup(params.SessionID)
	if sess == nil {
		s.fail(req, CodeInvalidParams, "invalid params: unknown sessionId")
		return
	}
	sess.abort()
	s.writeResult(req.ID, map[string]any{})
}

type sessionInfo struct {
	SessionID string `json:"sessionId"`
	CWD       string `json:"cwd"`
	Model     string `json:"model"`
	Running   bool   `json:"running"`
}

func (s *Server) handleList(req request) {
	s.mu.Lock()
	list := make([]sessionInfo, 0, len(s.sessions))
	for _, sess := range s.sessions {
		list = append(list, sessionInfo{
			SessionID: sess.id,
			CWD:       sess.cwd,
			Model:     sess.model,
			Running:   sess.running(),
		})
	}
	s.mu.Unlock()
	s.writeResult(req.ID, map[string]any{"sessions": list})
}

func (s *Server) lookup(id string) *session {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.sessions[id]
}

func (s *Server) cancelAll() {
	s.mu.Lock()
	list := make([]*session, 0, len(s.sessions))
	for _, sess := range s.sessions {
		list = append(list, sess)
	}
	s.mu.Unlock()
	for _, sess := range list {
		sess.abort()
	}
}

func promptText(content []struct {
	Type string `json:"type"`
	Text string `json:"text"`
}) (string, bool) {
	parts := make([]string, 0, len(content))
	for _, c := range content {
		if c.Type != "text" {
			return "", false
		}
		parts = append(parts, c.Text)
	}
	text := strings.TrimSpace(strings.Join(parts, "\n"))
	if text == "" {
		return "", false
	}
	return text, true
}

func stopReason(ctx context.Context, reported string, err error) string {
	if err != nil {
		if ctx.Err() != nil || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			return "cancelled"
		}
		return "error"
	}
	if reported == "" {
		return "done"
	}
	return reported
}

func (s *Server) emit(sessionID string, u Update) {
	s.write(map[string]any{
		"jsonrpc": "2.0",
		"method":  "session/update",
		"params": map[string]any{
			"sessionId": sessionID,
			"update":    u,
		},
	})
}

func (s *Server) writeResult(id json.RawMessage, result any) {
	if !hasID(id) {
		return
	}
	s.write(response{JSONRPC: "2.0", ID: id, Result: result})
}

// fail reports an error only for requests; JSON-RPC notifications (no id) get
// no response.
func (s *Server) fail(req request, code int, message string) {
	if !hasID(req.ID) {
		return
	}
	s.writeError(req.ID, code, message)
}

func hasID(id json.RawMessage) bool {
	return len(id) > 0 && string(id) != "null"
}

func (s *Server) writeError(id json.RawMessage, code int, message string) {
	if len(id) == 0 {
		id = json.RawMessage("null")
	}
	s.write(response{JSONRPC: "2.0", ID: id, Error: &rpcError{Code: code, Message: message}})
}

func (s *Server) write(v any) {
	b, err := json.Marshal(v)
	if err != nil {
		fmt.Fprintf(s.opts.Err, "acp: encode message: %v\n", err)
		return
	}
	b = append(b, '\n')
	s.wmu.Lock()
	defer s.wmu.Unlock()
	if _, err := s.opts.Out.Write(b); err != nil {
		fmt.Fprintf(s.opts.Err, "acp: write message: %v\n", err)
	}
}

func newSessionID() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(b[:]), nil
}

type sessionHooks struct {
	srv       *Server
	sessionID string
}

func (h sessionHooks) PreTool(_ context.Context, name string, args json.RawMessage) error {
	h.srv.emit(h.sessionID, Update{Type: "tool", Name: name, Status: "start", Arguments: string(args)})
	return nil
}

func (h sessionHooks) PostTool(_ context.Context, name, output string, isError bool) {
	h.srv.emit(h.sessionID, Update{Type: "tool", Name: name, Status: "end", Output: output, IsError: isError})
}
