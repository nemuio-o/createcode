package acp

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/nemuio-o/createcode/internal/agent"
	"github.com/nemuio-o/createcode/internal/provider"
	"github.com/nemuio-o/createcode/internal/tool"
)

type fakeCompleter struct {
	mu        sync.Mutex
	calls     int
	reply     string
	toolCall  *provider.ToolCall
	started   chan struct{}
	block     bool
	delay     time.Duration
	callModel string
}

type repeatedToolCompleter struct {
	calls       int
	toolReplies int
}

func (f *repeatedToolCompleter) Chat(context.Context, string, []provider.Message, []provider.Tool) (*provider.ChatResponse, error) {
	f.calls++
	if f.calls <= f.toolReplies {
		return &provider.ChatResponse{Choices: []provider.Choice{{Message: provider.Message{
			Role: provider.RoleAssistant,
			ToolCalls: []provider.ToolCall{{
				ID:       fmt.Sprintf("size-%d", f.calls),
				Type:     "function",
				Function: provider.FunctionCall{Name: "size_probe", Arguments: fmt.Sprintf(`{"index":%d}`, f.calls)},
			}},
		}}}}, nil
	}
	return &provider.ChatResponse{Choices: []provider.Choice{{Message: provider.Message{Role: provider.RoleAssistant, Content: "done"}}}}, nil
}

type sizeProbeTool struct{ runs int }

func (s *sizeProbeTool) Name() string        { return "size_probe" }
func (s *sizeProbeTool) Description() string { return "counts strategy-limited tool calls" }
func (s *sizeProbeTool) Parameters() json.RawMessage {
	return json.RawMessage(`{"type":"object","properties":{}}`)
}
func (s *sizeProbeTool) RequiresApproval() bool { return false }
func (s *sizeProbeTool) Run(context.Context, json.RawMessage) (tool.Result, error) {
	s.runs++
	return tool.Result{Output: "ok"}, nil
}

func (f *fakeCompleter) Chat(ctx context.Context, model string, _ []provider.Message, _ []provider.Tool) (*provider.ChatResponse, error) {
	f.mu.Lock()
	f.calls++
	n := f.calls
	reply := f.reply
	tc := f.toolCall
	started := f.started
	block := f.block
	delay := f.delay
	f.callModel = model
	f.mu.Unlock()

	if started != nil {
		select {
		case started <- struct{}{}:
		default:
		}
	}
	if delay > 0 {
		select {
		case <-time.After(delay):
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	if block {
		<-ctx.Done()
		return nil, ctx.Err()
	}
	if tc != nil && n == 1 {
		return &provider.ChatResponse{Choices: []provider.Choice{{Message: provider.Message{
			Role:      provider.RoleAssistant,
			ToolCalls: []provider.ToolCall{*tc},
		}}}}, nil
	}
	return &provider.ChatResponse{
		Choices: []provider.Choice{{Message: provider.Message{Role: provider.RoleAssistant, Content: reply}}},
		Usage:   provider.Usage{PromptTokens: 1, CompletionTokens: 1},
	}, nil
}

type wire struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params"`
	Result  json.RawMessage `json:"result"`
	Error   *struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

type updateNote struct {
	SessionID string `json:"sessionId"`
	Update    Update `json:"update"`
}

type harness struct {
	in     *io.PipeWriter
	lines  chan string
	cancel context.CancelFunc
	done   chan error
}

func newHarness(t *testing.T, opts Options) *harness {
	t.Helper()
	clientR, clientW := io.Pipe()
	serverR, serverW := io.Pipe()
	opts.In = clientR
	opts.Out = serverW
	opts.Err = io.Discard
	srv := New(opts)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- srv.Serve(ctx) }()
	h := &harness{in: clientW, lines: make(chan string, 256), cancel: cancel, done: done}
	go func() {
		sc := bufio.NewScanner(serverR)
		for sc.Scan() {
			h.lines <- sc.Text()
		}
		close(h.lines)
	}()
	t.Cleanup(func() {
		cancel()
		_ = clientW.Close()
		select {
		case <-done:
		case <-time.After(3 * time.Second):
		}
		_ = serverR.Close()
	})
	return h
}

func (h *harness) send(t *testing.T, v any) {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fmt.Fprintf(h.in, "%s\n", b); err != nil {
		t.Fatal(err)
	}
}

func (h *harness) sendRaw(t *testing.T, line string) {
	t.Helper()
	if _, err := fmt.Fprintf(h.in, "%s\n", line); err != nil {
		t.Fatal(err)
	}
}

func (h *harness) next(t *testing.T) wire {
	t.Helper()
	select {
	case line, ok := <-h.lines:
		if !ok {
			t.Fatal("server closed stdout")
		}
		var w wire
		if err := json.Unmarshal([]byte(line), &w); err != nil {
			t.Fatalf("invalid server line %q: %v", line, err)
		}
		return w
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for a server message")
	}
	return wire{}
}

// respond collects messages until every wanted response id has arrived and
// returns the responses plus the session/update notifications seen on the way.
func (h *harness) respond(t *testing.T, ids ...string) (map[string]wire, []updateNote) {
	t.Helper()
	want := map[string]bool{}
	for _, id := range ids {
		want[id] = true
	}
	got := map[string]wire{}
	var notes []updateNote
	for len(got) < len(ids) {
		w := h.next(t)
		if w.Method == "session/update" {
			var n updateNote
			if err := json.Unmarshal(w.Params, &n); err != nil {
				t.Fatalf("bad session/update params: %v", err)
			}
			notes = append(notes, n)
			continue
		}
		if len(w.ID) > 0 {
			key := string(w.ID)
			if want[key] {
				if w.Error != nil {
					t.Fatalf("request %s failed: %+v", key, w.Error)
				}
				got[key] = w
				delete(want, key)
			}
		}
	}
	return got, notes
}

func makeRequest(id int, method string, params any) map[string]any {
	m := map[string]any{"jsonrpc": "2.0", "id": id, "method": method}
	if params != nil {
		m["params"] = params
	}
	return m
}

type echoTool struct{}

func (echoTool) Name() string                { return "echo" }
func (echoTool) Description() string         { return "echo back" }
func (echoTool) Parameters() json.RawMessage { return json.RawMessage(`{"type":"object"}`) }
func (echoTool) RequiresApproval() bool      { return false }
func (echoTool) Run(context.Context, json.RawMessage) (tool.Result, error) {
	return tool.Result{Output: "pong"}, nil
}

func TestInitializeNewAndPrompt(t *testing.T) {
	h := newHarness(t, Options{Client: &fakeCompleter{reply: "hello back"}, Model: "test-model"})
	cwd := t.TempDir()

	h.send(t, makeRequest(1, "initialize", nil))
	initResp := h.next(t)
	if initResp.Error != nil {
		t.Fatalf("initialize error: %+v", initResp.Error)
	}
	var init struct {
		ProtocolVersion string          `json:"protocolVersion"`
		Capabilities    map[string]bool `json:"capabilities"`
	}
	if err := json.Unmarshal(initResp.Result, &init); err != nil {
		t.Fatal(err)
	}
	if init.ProtocolVersion != "1" || !init.Capabilities["prompt"] || !init.Capabilities["cancel"] || !init.Capabilities["sessions"] {
		t.Fatalf("unexpected initialize result: %+v", init)
	}

	h.send(t, makeRequest(2, "session/new", map[string]any{"cwd": cwd}))
	responses, _ := h.respond(t, "2")
	var created struct {
		SessionID string `json:"sessionId"`
	}
	if err := json.Unmarshal(responses["2"].Result, &created); err != nil {
		t.Fatal(err)
	}
	if created.SessionID == "" {
		t.Fatal("empty sessionId")
	}

	h.send(t, makeRequest(3, "session/list", nil))
	responses, _ = h.respond(t, "3")
	var listed struct {
		Sessions []sessionInfo `json:"sessions"`
	}
	if err := json.Unmarshal(responses["3"].Result, &listed); err != nil {
		t.Fatal(err)
	}
	if len(listed.Sessions) != 1 {
		t.Fatalf("want 1 session, got %+v", listed.Sessions)
	}
	if listed.Sessions[0].SessionID != created.SessionID {
		t.Fatalf("session id mismatch: %+v", listed.Sessions[0])
	}
	if filepath.Clean(listed.Sessions[0].CWD) != filepath.Clean(cwd) {
		t.Fatalf("cwd mismatch: %+v", listed.Sessions[0])
	}
	if listed.Sessions[0].Model != "test-model" {
		t.Fatalf("model mismatch: %+v", listed.Sessions[0])
	}

	h.send(t, makeRequest(4, "session/prompt", map[string]any{
		"sessionId": created.SessionID,
		"content":   []map[string]any{{"type": "text", "text": "hi"}},
	}))
	responses, notes := h.respond(t, "4")
	var promptResult struct {
		StopReason string `json:"stopReason"`
	}
	if err := json.Unmarshal(responses["4"].Result, &promptResult); err != nil {
		t.Fatal(err)
	}
	if promptResult.StopReason != "done" {
		t.Fatalf("stopReason = %q, want done", promptResult.StopReason)
	}
	var sawMessage, sawDone bool
	for _, n := range notes {
		if n.SessionID != created.SessionID {
			t.Fatalf("update for wrong session: %+v", n)
		}
		switch n.Update.Type {
		case "message":
			if n.Update.Text == "hello back" && n.Update.Role == "assistant" {
				sawMessage = true
			}
		case "done":
			if n.Update.StopReason == "done" {
				sawDone = true
			}
		}
	}
	if !sawMessage || !sawDone {
		t.Fatalf("missing updates: message=%v done=%v (%+v)", sawMessage, sawDone, notes)
	}
}

func TestTaskSizeStrategyBoundsACPPromptAndPreservesExplicitLimit(t *testing.T) {
	run := func(prompt string, maxSteps int) (int, error) {
		completer := &repeatedToolCompleter{toolReplies: 9}
		probe := &sizeProbeTool{}
		ag := agent.New(completer, "test-model", "", tool.NewRegistry(probe), nil)
		srv := &Server{opts: Options{}}
		srv.applyTaskStrategy(&session{ag: ag, maxSteps: maxSteps}, prompt)
		_, err := ag.Run(context.Background(), prompt)
		return probe.runs, err
	}

	if calls, err := run("fix a typo", 0); err == nil || calls != 8 {
		t.Fatalf("small task calls=%d err=%v, want 8 calls and a strategy limit error", calls, err)
	}
	if calls, err := run("refactor the parser", 0); err != nil || calls != 9 {
		t.Fatalf("large task calls=%d err=%v, want 9 calls and success", calls, err)
	}
	if calls, err := run("refactor the parser", 3); err == nil || calls != 3 {
		t.Fatalf("large task with explicit limit calls=%d err=%v, want configured limit 3", calls, err)
	}
}

func TestNewSessionResolvesWorkspaceBudget(t *testing.T) {
	completer := &repeatedToolCompleter{toolReplies: 9}
	probe := &sizeProbeTool{}
	server := New(Options{
		Client: completer,
		Out:    io.Discard,
		Registry: func(*tool.Workspace) *tool.Registry {
			return tool.NewRegistry(probe)
		},
		BudgetFactory: func(string) (int, int) {
			return 1234, 7
		},
	})
	sess, err := server.newSession(t.TempDir(), "test-model")
	if err != nil {
		t.Fatal(err)
	}
	if sess.budgetTokens != 1234 || sess.maxSteps != 7 {
		t.Fatalf("session budgets=%d/%d, want workspace budget 1234/7", sess.budgetTokens, sess.maxSteps)
	}
	server.applyTaskStrategy(sess, "refactor the parser")
	if _, err := sess.ag.Run(context.Background(), "refactor the parser"); err == nil || probe.runs != 7 || completer.calls != 7 {
		t.Fatalf("workspace step budget tools=%d provider calls=%d err=%v, want both capped at 7", probe.runs, completer.calls, err)
	}
}

func TestNewSessionAppliesWorkspaceTokenBudget(t *testing.T) {
	completer := &budgetCompleter{}
	probe := &sizeProbeTool{}
	server := New(Options{
		Client: completer,
		Out:    io.Discard,
		Registry: func(*tool.Workspace) *tool.Registry {
			return tool.NewRegistry(probe)
		},
		BudgetFactory: func(string) (int, int) {
			return 1, 7
		},
	})
	sess, err := server.newSession(t.TempDir(), "test-model")
	if err != nil {
		t.Fatal(err)
	}
	server.applyTaskStrategy(sess, "fix a typo")
	if _, err := sess.ag.Run(context.Background(), "fix a typo"); err == nil || completer.calls != 1 || probe.runs != 1 {
		t.Fatalf("workspace token budget provider calls=%d tool runs=%d err=%v, want one admitted request then stop", completer.calls, probe.runs, err)
	}
}

func TestTaskSizeStrategyHonorsExplicitZeroRetries(t *testing.T) {
	completer := &retryOnceCompleter{}
	ag := agent.New(completer, "test-model", "", nil, nil)
	server := &Server{opts: Options{RetriesConfigured: true}}
	server.applyTaskStrategy(&session{ag: ag}, "refactor the parser")
	_, err := ag.Run(context.Background(), "refactor the parser")
	if err == nil || completer.calls != 1 {
		t.Fatalf("large task calls=%d err=%v, want one failed attempt with explicit zero retries", completer.calls, err)
	}
}

type retryOnceCompleter struct{ calls int }

func (r *retryOnceCompleter) Chat(context.Context, string, []provider.Message, []provider.Tool) (*provider.ChatResponse, error) {
	r.calls++
	return nil, fmt.Errorf("synthetic failure")
}

type budgetCompleter struct{ calls int }

func (b *budgetCompleter) Chat(context.Context, string, []provider.Message, []provider.Tool) (*provider.ChatResponse, error) {
	b.calls++
	return &provider.ChatResponse{
		Choices: []provider.Choice{{Message: provider.Message{
			Role: provider.RoleAssistant,
			ToolCalls: []provider.ToolCall{{
				ID:       "budget-call",
				Type:     "function",
				Function: provider.FunctionCall{Name: "size_probe", Arguments: `{}`},
			}},
		}}},
		Usage: provider.Usage{PromptTokens: 1, CompletionTokens: 1},
	}, nil
}

func TestPromptEmitsToolUpdates(t *testing.T) {
	fake := &fakeCompleter{
		reply: "finished",
		toolCall: &provider.ToolCall{
			ID:       "call-1",
			Type:     "function",
			Function: provider.FunctionCall{Name: "echo", Arguments: `{}`},
		},
	}
	h := newHarness(t, Options{
		Client: fake,
		Model:  "test-model",
		Registry: func(*tool.Workspace) *tool.Registry {
			return tool.NewRegistry(echoTool{})
		},
	})

	h.send(t, makeRequest(1, "session/new", map[string]any{"cwd": t.TempDir()}))
	responses, _ := h.respond(t, "1")
	var created struct {
		SessionID string `json:"sessionId"`
	}
	if err := json.Unmarshal(responses["1"].Result, &created); err != nil {
		t.Fatal(err)
	}

	h.send(t, makeRequest(2, "session/prompt", map[string]any{
		"sessionId": created.SessionID,
		"content":   []map[string]any{{"type": "text", "text": "run echo"}},
	}))
	responses, notes := h.respond(t, "2")
	var promptResult struct {
		StopReason string `json:"stopReason"`
	}
	if err := json.Unmarshal(responses["2"].Result, &promptResult); err != nil {
		t.Fatal(err)
	}
	if promptResult.StopReason != "done" {
		t.Fatalf("stopReason = %q", promptResult.StopReason)
	}
	var starts, ends, messages int
	for _, n := range notes {
		switch n.Update.Type {
		case "tool":
			if n.Update.Name != "echo" {
				continue
			}
			switch n.Update.Status {
			case "start":
				starts++
			case "end":
				ends++
				if n.Update.Output != "pong" || n.Update.IsError {
					t.Fatalf("unexpected tool end update: %+v", n.Update)
				}
			}
		case "message":
			if n.Update.Text == "finished" {
				messages++
			}
		}
	}
	if starts != 1 || ends != 1 || messages != 1 {
		t.Fatalf("starts=%d ends=%d messages=%d notes=%+v", starts, ends, messages, notes)
	}
}

func TestCancelStopsPrompt(t *testing.T) {
	started := make(chan struct{}, 1)
	fake := &fakeCompleter{block: true, started: started}
	h := newHarness(t, Options{Client: fake, Model: "test-model"})

	h.send(t, makeRequest(1, "session/new", map[string]any{"cwd": t.TempDir()}))
	responses, _ := h.respond(t, "1")
	var created struct {
		SessionID string `json:"sessionId"`
	}
	if err := json.Unmarshal(responses["1"].Result, &created); err != nil {
		t.Fatal(err)
	}

	h.send(t, makeRequest(2, "session/prompt", map[string]any{
		"sessionId": created.SessionID,
		"content":   []map[string]any{{"type": "text", "text": "wait forever"}},
	}))
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("prompt never reached the provider")
	}

	h.send(t, makeRequest(3, "session/cancel", map[string]any{"sessionId": created.SessionID}))
	responses, notes := h.respond(t, "2", "3")
	if responses["3"].Error != nil {
		t.Fatalf("cancel error: %+v", responses["3"].Error)
	}
	var promptResult struct {
		StopReason string `json:"stopReason"`
	}
	if err := json.Unmarshal(responses["2"].Result, &promptResult); err != nil {
		t.Fatal(err)
	}
	if promptResult.StopReason != "cancelled" {
		t.Fatalf("stopReason = %q, want cancelled", promptResult.StopReason)
	}
	var sawDone bool
	for _, n := range notes {
		if n.Update.Type == "done" && n.Update.StopReason == "cancelled" {
			sawDone = true
		}
	}
	if !sawDone {
		t.Fatalf("missing cancelled done update: %+v", notes)
	}
}

func TestUnknownMethod(t *testing.T) {
	h := newHarness(t, Options{Client: &fakeCompleter{reply: "x"}, Model: "m"})
	h.send(t, makeRequest(7, "session/nope", nil))
	w := h.next(t)
	if w.Error == nil || w.Error.Code != CodeMethodNotFound {
		t.Fatalf("want -32601, got %+v", w)
	}
}

func TestBrokenJSON(t *testing.T) {
	h := newHarness(t, Options{Client: &fakeCompleter{reply: "x"}, Model: "m"})
	h.sendRaw(t, `{"jsonrpc":"2.0","id":1,"method":`)
	w := h.next(t)
	if w.Error == nil || w.Error.Code != CodeParseError {
		t.Fatalf("want -32700, got %+v", w)
	}
	if string(w.ID) != "null" {
		t.Fatalf("want id null, got %s", w.ID)
	}
}

func TestInvalidParams(t *testing.T) {
	h := newHarness(t, Options{Client: &fakeCompleter{reply: "x"}, Model: "m"})
	h.send(t, makeRequest(8, "session/new", map[string]any{}))
	w := h.next(t)
	if w.Error == nil || w.Error.Code != CodeInvalidParams {
		t.Fatalf("want -32602, got %+v", w)
	}
}

func TestConcurrentSessions(t *testing.T) {
	fake := &fakeCompleter{reply: "ok", delay: 50 * time.Millisecond}
	h := newHarness(t, Options{Client: fake, Model: "test-model"})

	h.send(t, makeRequest(1, "session/new", map[string]any{"cwd": t.TempDir()}))
	h.send(t, makeRequest(2, "session/new", map[string]any{"cwd": t.TempDir()}))
	responses, _ := h.respond(t, "1", "2")
	ids := make([]string, 0, 2)
	for _, key := range []string{"1", "2"} {
		var created struct {
			SessionID string `json:"sessionId"`
		}
		if err := json.Unmarshal(responses[key].Result, &created); err != nil {
			t.Fatalf("key %s wire=%+v raw=%q: %v", key, responses[key], string(responses[key].Result), err)
		}
		ids = append(ids, created.SessionID)
	}
	if ids[0] == ids[1] {
		t.Fatal("sessions must have distinct ids")
	}

	h.send(t, makeRequest(3, "session/prompt", map[string]any{
		"sessionId": ids[0],
		"content":   []map[string]any{{"type": "text", "text": "one"}},
	}))
	h.send(t, makeRequest(4, "session/prompt", map[string]any{
		"sessionId": ids[1],
		"content":   []map[string]any{{"type": "text", "text": "two"}},
	}))
	responses, _ = h.respond(t, "3", "4")
	for _, key := range []string{"3", "4"} {
		var result struct {
			StopReason string `json:"stopReason"`
		}
		if err := json.Unmarshal(responses[key].Result, &result); err != nil {
			t.Fatal(err)
		}
		if result.StopReason != "done" {
			t.Fatalf("response %s stopReason = %q", key, result.StopReason)
		}
	}
}
