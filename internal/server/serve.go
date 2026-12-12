package server

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"mime"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/nemuio-o/createcode/internal/agent"
	"github.com/nemuio-o/createcode/internal/agentdef"
	"github.com/nemuio-o/createcode/internal/agentrun"
	"github.com/nemuio-o/createcode/internal/apiroutes"
	"github.com/nemuio-o/createcode/internal/approval"
	"github.com/nemuio-o/createcode/internal/attach"
	"github.com/nemuio-o/createcode/internal/audit"
	"github.com/nemuio-o/createcode/internal/buildinfo"
	"github.com/nemuio-o/createcode/internal/checkpoint"
	"github.com/nemuio-o/createcode/internal/command"
	"github.com/nemuio-o/createcode/internal/config"
	"github.com/nemuio-o/createcode/internal/core"
	"github.com/nemuio-o/createcode/internal/devserver"
	"github.com/nemuio-o/createcode/internal/github"
	"github.com/nemuio-o/createcode/internal/hooks"
	"github.com/nemuio-o/createcode/internal/i18n"
	"github.com/nemuio-o/createcode/internal/keepawake"
	"github.com/nemuio-o/createcode/internal/keymap"
	"github.com/nemuio-o/createcode/internal/localauth"
	"github.com/nemuio-o/createcode/internal/mcp"
	"github.com/nemuio-o/createcode/internal/model"
	"github.com/nemuio-o/createcode/internal/plugin"
	"github.com/nemuio-o/createcode/internal/provider"
	"github.com/nemuio-o/createcode/internal/release"
	"github.com/nemuio-o/createcode/internal/run"
	"github.com/nemuio-o/createcode/internal/sandboxmode"
	"github.com/nemuio-o/createcode/internal/schedule"
	"github.com/nemuio-o/createcode/internal/session"
	"github.com/nemuio-o/createcode/internal/share"
	"github.com/nemuio-o/createcode/internal/skill"
	"github.com/nemuio-o/createcode/internal/tailnet"
	"github.com/nemuio-o/createcode/internal/tasktpl"
	"github.com/nemuio-o/createcode/internal/terminal"
	"github.com/nemuio-o/createcode/internal/textutil"
	"github.com/nemuio-o/createcode/internal/tool"
	usagepkg "github.com/nemuio-o/createcode/internal/usage"
	"github.com/nemuio-o/createcode/internal/webpush"
	"github.com/nemuio-o/createcode/internal/webui"
	"github.com/nemuio-o/createcode/internal/workspacetrust"
	"github.com/nemuio-o/createcode/internal/worktree"

	"golang.org/x/term"
)

const serveWaitDefault = 30 * time.Second

func applyPromptStrategy(ag *agent.Agent, prompt string, budgetSteps int) {
	ag.ApplyStrategy(agent.ResolveStrategy(prompt, agent.SizeAuto))
	ag.SetMaxSteps(budgetSteps)
	if retries, configured := os.LookupEnv("CREATECODE_RETRIES"); configured && strings.TrimSpace(retries) != "" {
		ag.SetRetries(retriesFromEnv())
	}
}

// apiVersion is the version of the /api surface, reported by /api/version and
// the X-API-Version response header.
const apiVersion = "1"

type promptEffortKey struct{}

func withPromptEffort(ctx context.Context, effort string) context.Context {
	return context.WithValue(ctx, promptEffortKey{}, effort)
}

func promptEffort(ctx context.Context) string {
	effort, _ := ctx.Value(promptEffortKey{}).(string)
	return effort
}

type promptImagesKey struct{}
type promptInlineImagesKey struct{}
type promptDisplayImagesKey struct{}

type inlinePromptImage struct {
	Name string `json:"name"`
	Data string `json:"data"`
}

func withPromptImages(ctx context.Context, paths []string) context.Context {
	if len(paths) == 0 {
		return ctx
	}
	return context.WithValue(ctx, promptImagesKey{}, append([]string(nil), paths...))
}

func promptImagePaths(ctx context.Context) []string {
	paths, _ := ctx.Value(promptImagesKey{}).([]string)
	return append([]string(nil), paths...)
}

func withPromptInlineImages(ctx context.Context, images []attach.Image) context.Context {
	if len(images) == 0 {
		return ctx
	}
	return context.WithValue(ctx, promptInlineImagesKey{}, append([]attach.Image(nil), images...))
}

func promptInlineImages(ctx context.Context) []attach.Image {
	images, _ := ctx.Value(promptInlineImagesKey{}).([]attach.Image)
	return append([]attach.Image(nil), images...)
}

func withPromptDisplayImages(ctx context.Context, images []attach.Image) context.Context {
	if len(images) == 0 {
		return ctx
	}
	return context.WithValue(ctx, promptDisplayImagesKey{}, append([]attach.Image(nil), images...))
}

func promptDisplayImages(ctx context.Context) []attach.Image {
	images, _ := ctx.Value(promptDisplayImagesKey{}).([]attach.Image)
	return append([]attach.Image(nil), images...)
}

const (
	maxPromptImages     = 4
	maxPromptImageBytes = 20 << 20
)

func loadPromptImages(root string, paths []string) ([]attach.Image, error) {
	if len(paths) > maxPromptImages {
		return nil, fmt.Errorf("at most %d images can be attached to one message", maxPromptImages)
	}
	images, err := attach.LoadImages(root, paths)
	if err != nil {
		return nil, err
	}
	return images, validatePromptImageLimits(images)
}

func loadInlinePromptImages(input []inlinePromptImage) ([]attach.Image, error) {
	if len(input) > maxPromptImages {
		return nil, fmt.Errorf("at most %d images can be attached to one message", maxPromptImages)
	}
	images := make([]attach.Image, 0, len(input))
	for _, item := range input {
		if len(item.Data) > ((10<<20)+2)/3*4 {
			return nil, fmt.Errorf("image %q exceeds the per-image limit", item.Name)
		}
		data, err := base64.StdEncoding.DecodeString(item.Data)
		if err != nil {
			return nil, fmt.Errorf("image %q contains invalid base64 data", item.Name)
		}
		name := strings.TrimSpace(strings.ReplaceAll(item.Name, "\\", "/"))
		parts := strings.Split(name, "/")
		name = parts[len(parts)-1]
		if name == "" || name == "." || name == ".." {
			name = "attached-image"
		}
		image, err := attach.FromBytes("browser-uploads/"+name, data)
		if err != nil {
			return nil, err
		}
		digest := sha256.Sum256(image.Data)
		image.Path = fmt.Sprintf("browser-upload/%s/%s", hex.EncodeToString(digest[:]), name)
		images = append(images, image)
	}
	return images, validatePromptImageLimits(images)
}

func loadInlineDisplayImages(input []inlinePromptImage) ([]attach.Image, error) {
	images, err := loadInlinePromptImages(input)
	if err != nil {
		return nil, err
	}
	for i := range images {
		if images[i].MediaType != "image/png" {
			return nil, fmt.Errorf("display previews must be PNG images")
		}
		images[i].Path = strings.Replace(images[i].Path, "browser-upload/", "browser-preview/", 1)
	}
	return images, nil
}

func validatePromptImageLimits(images []attach.Image) error {
	if len(images) > maxPromptImages {
		return fmt.Errorf("at most %d images can be attached to one message", maxPromptImages)
	}
	total := 0
	for _, image := range images {
		total += len(image.Data)
	}
	if total > maxPromptImageBytes {
		return fmt.Errorf("attached images exceed the %d MiB total limit", maxPromptImageBytes/(1<<20))
	}
	return nil
}

func workspaceRelativePaths(root string, paths []string) ([]string, error) {
	absRoot, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	out := make([]string, 0, len(paths))
	for _, path := range paths {
		abs := path
		if !filepath.IsAbs(abs) {
			abs = filepath.Join(absRoot, abs)
		}
		rel, err := filepath.Rel(absRoot, filepath.Clean(abs))
		if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return nil, fmt.Errorf("image path %q is outside the session workspace", path)
		}
		out = append(out, filepath.ToSlash(rel))
	}
	return out, nil
}

type promptPlan struct {
	Goal      string
	Done      string
	Audit     string
	AuditCmds []string
	MaxTurns  int
}

type promptPlanKey struct{}

func withPromptPlan(ctx context.Context, plan promptPlan) context.Context {
	return context.WithValue(ctx, promptPlanKey{}, plan)
}

func promptPlanFromContext(ctx context.Context) promptPlan {
	plan, _ := ctx.Value(promptPlanKey{}).(promptPlan)
	if plan.MaxTurns < 1 {
		plan.MaxTurns = 1
	}
	return plan
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	// Error payloads (errMap) are emitted as RFC 9457 problem+json so every
	// error response has the same shape.
	if m, ok := v.(map[string]string); ok && status >= 400 && m["error"] != "" {
		writeProblemDetail(w, status, m["error"])
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func errMap(err error) map[string]string { return map[string]string{"error": err.Error()} }

// promptError carries the HTTP status a failed prompt must return so each stage
// keeps the code the synchronous handler used before jobs were introduced.
type promptError struct {
	err    error
	status int
}

func (e *promptError) Error() string { return e.err.Error() }
func (e *promptError) Unwrap() error { return e.err }

func promptFail(status int, err error) error { return &promptError{err: err, status: status} }

func httpStatus(err error) int {
	var pe *promptError
	if errors.As(err, &pe) {
		return pe.status
	}
	return http.StatusBadGateway
}

// jobStatusFor maps a run error to a job status and message: an intentional
// cancellation is recorded as cancelled, matching the run ledger.
func jobStatusFor(err error) (string, string) {
	if err == nil {
		return run.JobDone, ""
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return run.JobCancelled, err.Error()
	}
	return run.JobFailed, err.Error()
}

// agentRegistry maps a session to the agent currently running it, so /inject can
// reach an in-flight run.
type agentRegistry struct {
	mu sync.Mutex
	m  map[string]*agent.Agent
}

func newAgentRegistry() *agentRegistry { return &agentRegistry{m: map[string]*agent.Agent{}} }

func (r *agentRegistry) add(sessionID string, ag *agent.Agent) {
	r.mu.Lock()
	r.m[sessionID] = ag
	r.mu.Unlock()
}

func (r *agentRegistry) remove(sessionID string) {
	r.mu.Lock()
	delete(r.m, sessionID)
	r.mu.Unlock()
}

func (r *agentRegistry) get(sessionID string) (*agent.Agent, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	ag, ok := r.m[sessionID]
	return ag, ok
}

func (r *agentRegistry) pending() map[string]int {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make(map[string]int, len(r.m))
	for sid, ag := range r.m {
		out[sid] = ag.Pending()
	}
	return out
}

type server struct {
	st       *session.Store
	token    string
	localIPC bool
	ledger   *run.Store
	live     *run.LiveRegistry
	agents   *agentRegistry
	asks     *askBroker
	sem      chan struct{}
	wait     time.Duration
	bus      *core.EventBus
	diag     *diagnosticBuffer
	rate     *rateLimiter
	// login throttles failed /ui/login attempts per client IP.
	login             *rateLimiter
	fileMu            sync.Mutex
	terminals         *terminal.Manager
	tempWorkspaceRoot string
	shares            *share.Store
	retentionBase     string
	newsMu            sync.Mutex
	newsCache         map[string]newsFeed
	// keepalive is the SSE comment interval (default 15s).
	keepalive time.Duration
	// gh runs the GitHub CLI (overridable in tests).
	gh github.Runner
	// runFn overrides prompt execution (tests inject a fake runner).
	runFn             func(ctx context.Context, live *run.LiveRegistry, agents *agentRegistry, sessionID, cwd, prompt, mode string) (string, string, error)
	asyncRuns         sync.WaitGroup
	queueDrains       sync.WaitGroup
	backgroundWorkers sync.WaitGroup
	backgroundCtx     context.Context
	cancelBackground  context.CancelFunc
	triggerWatchMu    sync.Mutex
	triggerWatchers   map[string]*triggerWatcher
	triggerWatchClose bool
	// runLocks serialises executions per session. Two concurrent prompts would
	// otherwise interleave history and mutate the same working tree.
	runLocks sync.Map
	// keepAwake counts active runs and prevents sleep when the setting is on.
	keepAwake *keepawake.Controller
	// runTimeout is the default wall-clock limit for a run (0 = none).
	runTimeout time.Duration
	// editorRun launches the configured editor (tests inject a fake).
	editorRun editorLaunch
	// sessions holds browser sessions for the web surface. Pairing links are
	// one-time capabilities that mint a session.
	sessions *webSessionStore
	pairings *pairingStore
	// web is non-nil only when the server runs with --web.
	web *webConfig
	// Web Push state. The VAPID key is loaded once and never logged; the
	// remaining fields are injection points for tests.
	pushKeyMu     sync.Mutex
	pushKeys      *webpush.VAPIDKeys
	pushKeyLoad   func() (*webpush.VAPIDKeys, error)
	pushClient    *http.Client
	pushNow       func() time.Time
	pushAllowHost func(string) bool
	pushSem       chan struct{}
}

// lockSessionRun takes the per-session execution lock. It reports false when a
// run for the session is already in flight.
func (s *server) lockSessionRun(sessionID string) (release func(), ok bool) {
	if sessionID == "" {
		return func() {}, true
	}
	v, _ := s.runLocks.LoadOrStore(sessionID, &sync.Mutex{})
	mu := v.(*sync.Mutex)
	if !mu.TryLock() {
		return nil, false
	}
	return mu.Unlock, true
}

// waitSessionRun is the blocking variant used by queue workers: it waits for an
// in-flight run of the same session and honours context cancellation.
func (s *server) waitSessionRun(ctx context.Context, sessionID string) (func(), error) {
	if sessionID == "" {
		return func() {}, nil
	}
	v, _ := s.runLocks.LoadOrStore(sessionID, &sync.Mutex{})
	mu := v.(*sync.Mutex)
	for {
		if mu.TryLock() {
			return mu.Unlock, nil
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(250 * time.Millisecond):
		}
	}
}

type selectedAgentKey struct{}

func withSelectedAgent(ctx context.Context, selected *session.AgentDef) context.Context {
	if selected == nil {
		return ctx
	}
	return context.WithValue(ctx, selectedAgentKey{}, *selected)
}

func agentSystemInstructions(system string, selected session.AgentDef) string {
	if strings.TrimSpace(selected.System) == "" {
		return system
	}
	return strings.TrimSpace(system + "\n\n" + selected.System)
}

func newServer(st *session.Store, token string, ledger *run.Store, max int, wait time.Duration) *server {
	if max <= 0 {
		max = 2
	}
	if wait <= 0 {
		wait = serveWaitDefault
	}
	configDir, _ := os.UserConfigDir()
	var tempWorkspaceRoot string
	if configDir != "" {
		tempWorkspaceRoot = filepath.Join(configDir, "CreateCode", "workspaces")
	}
	shares, _ := share.Open()
	backgroundCtx, cancelBackground := context.WithCancel(context.Background())
	asks := newAskBroker()
	asks.st = st
	s := &server{
		st:                st,
		token:             token,
		ledger:            ledger,
		live:              run.NewLiveRegistry(),
		agents:            newAgentRegistry(),
		asks:              asks,
		sem:               make(chan struct{}, max),
		wait:              wait,
		bus:               core.NewEventBus(256),
		diag:              newDiagnostics(),
		rate:              newRateLimiter(600, time.Minute),
		login:             newRateLimiter(10, time.Minute),
		keepalive:         15 * time.Second,
		gh:                github.Exec,
		terminals:         terminal.NewManager(),
		tempWorkspaceRoot: tempWorkspaceRoot,
		shares:            shares,
		keepAwake:         keepawake.NewController(),
		runTimeout:        parseRunTimeoutEnv(),
		backgroundCtx:     backgroundCtx,
		cancelBackground:  cancelBackground,
		sessions:          newWebSessionStore(),
		pairings:          newPairingStore(),
		pushSem:           make(chan struct{}, 4),
	}
	s.asks.emit = s.emitSession
	return s
}

var errExecutionCapacity = errors.New("server execution capacity is full")

// acquireExecutionSlot reserves one of the server-wide execution slots. A zero
// timeout waits until capacity is available or the context is cancelled.
func acquireExecutionSlot(ctx context.Context, sem chan struct{}, timeout time.Duration) (func(), error) {
	if sem == nil {
		return func() {}, nil
	}
	if timeout <= 0 {
		select {
		case sem <- struct{}{}:
			return func() { <-sem }, nil
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	select {
	case sem <- struct{}{}:
		return func() { <-sem }, nil
	case <-timer.C:
		return nil, errExecutionCapacity
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func tryAcquireExecutionSlot(sem chan struct{}) (func(), bool) {
	if sem == nil {
		return func() {}, true
	}
	select {
	case sem <- struct{}{}:
		return func() { <-sem }, true
	default:
		return nil, false
	}
}

func (s *server) maxConcurrency() int {
	if s != nil && s.sem != nil {
		return cap(s.sem)
	}
	if max := config.Resolve().MaxConcurrency; max > 0 {
		return max
	}
	return 2
}

// rateLimiter is a fixed-window per-subject limiter.
type rateLimiter struct {
	mu      sync.Mutex
	limit   int
	window  time.Duration
	windows map[string]*rateWindow
}

type rateWindow struct {
	count int
	start time.Time
}

func newRateLimiter(limit int, window time.Duration) *rateLimiter {
	return &rateLimiter{limit: limit, window: window, windows: map[string]*rateWindow{}}
}

// allow reports whether subject may make a request now, counting it against the
// current window (resetting when the window elapses). A limit <= 0 disables.
func (r *rateLimiter) allow(subject string, now time.Time) bool {
	if r == nil || r.limit <= 0 {
		return true
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	w := r.windows[subject]
	if w == nil || now.Sub(w.start) >= r.window {
		r.windows[subject] = &rateWindow{count: 1, start: now}
		return true
	}
	w.count++
	return w.count <= r.limit
}

// blocked reports whether subject has already reached the limit in the current
// window, without counting the check as a request.
func (r *rateLimiter) blocked(subject string, now time.Time) bool {
	if r == nil || r.limit <= 0 {
		return false
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	w := r.windows[subject]
	if w == nil || now.Sub(w.start) >= r.window {
		return false
	}
	return w.count >= r.limit
}

// clientIP returns the host part of the request's remote address.
func clientIP(r *http.Request) string {
	if host, _, err := net.SplitHostPort(r.RemoteAddr); err == nil {
		return host
	}
	return r.RemoteAddr
}

// emit persists and publishes a JSON event (no session tag).
func (s *server) emit(typ string, v any) { s.emitSession("", typ, v) }

// emitSession persists and publishes a JSON event tagged with a session.
// Persisting first lets the durable id and the bus id match, so /events can
// replay from the DB on a gap.
func (s *server) emitSession(session, typ string, v any) {
	data, err := json.Marshal(v)
	if err != nil {
		return
	}
	var id int64
	if s.st != nil {
		if n, aerr := s.st.AppendEvent(context.Background(), session, typ, string(data)); aerr == nil {
			id = n
		}
	}
	if s.bus == nil {
		return
	}
	if id > 0 {
		s.bus.PublishAtS(id, session, typ, json.RawMessage(data))
	} else {
		s.bus.PublishSession(session, typ, json.RawMessage(data))
	}
}

// captureWriter records the status and body written by a handler while still
// forwarding them to the client.
type captureWriter struct {
	http.ResponseWriter
	status int
	buf    bytes.Buffer
}

func (c *captureWriter) WriteHeader(code int) {
	if c.status == 0 {
		c.status = code
	}
	c.ResponseWriter.WriteHeader(code)
}

func (c *captureWriter) Write(b []byte) (int, error) {
	if c.status == 0 {
		c.status = http.StatusOK
	}
	c.buf.Write(b)
	return c.ResponseWriter.Write(b)
}

func (s *server) handler() http.Handler {
	mux := apiroutes.NewMux()
	s.registerRoutes(mux)
	return s.authState(s.requestID(s.diagnosticRequests(s.originGuard(s.authorize(s.rateLimit(s.requireScope(s.idempotency(mux))))))))
}

// authState advertises whether the API requires a token. An operator who left
// the server open can see that from any response instead of discovering it from
// the absence of a 401.
func (s *server) authState(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.TrimSpace(s.token) != "" {
			w.Header().Set("x-createcode-auth", "token")
		} else {
			w.Header().Set("x-createcode-auth", "none")
		}
		next.ServeHTTP(w, r)
	})
}

func (s *server) registerRoutes(mux *apiroutes.Mux) {
	mux.HandleFunc("/health", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	})
	mux.HandleFunc("/mcp", s.handleMCPPublish)
	mux.HandleFunc("/api/v1/version", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{"version": buildinfo.Version, "apiVersion": apiVersion})
	})
	mux.HandleFunc("/share/{token}", s.handlePublicShare)
	mux.HandleFunc("/api/v1/shares", s.handleShares)
	mux.HandleFunc("/api/v1/shares/{token}", s.handleShareItem)
	mux.HandleFunc("/api/v1/sessions", func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet:
			limit := parseLimit(r.URL.Query().Get("limit"), 50, 200)
			offset := decodeCursor(r.URL.Query().Get("cursor"))
			var list []session.Session
			var err error
			if info, authenticated := authFrom(r.Context()); authenticated && !info.scopes["admin"] {
				list, err = s.st.ListSessionsPageForSubject(r.Context(), limit, offset, info.subject)
			} else {
				list, err = s.st.ListSessionsPage(r.Context(), limit, offset)
			}
			if err != nil {
				writeJSON(w, http.StatusInternalServerError, errMap(err))
				return
			}
			writeJSON(w, http.StatusOK, pageResponse(list, limit, offset, len(list)))
		case http.MethodPost:
			if !requireIdempotencyKey(w, r) {
				return
			}
			var body struct {
				Title         string `json:"title"`
				Cwd           string `json:"cwd"`
				Model         string `json:"model"`
				WorkspaceType string `json:"workspaceType"`
			}
			rawBody, readErr := io.ReadAll(r.Body)
			if readErr != nil || json.Unmarshal(rawBody, &body) != nil {
				writeProblem(w, http.StatusBadRequest, "invalid body", "invalid JSON body")
				return
			}
			if body.WorkspaceType == "temporary" {
				if strings.TrimSpace(body.Cwd) != "" {
					writeProblem(w, http.StatusBadRequest, "invalid temporary workspace", "temporary workspaces are assigned by the server; cwd must be omitted")
					return
				}
				if s.tempWorkspaceRoot == "" {
					writeProblem(w, http.StatusInternalServerError, "workspace unavailable", "the server has no persistent user data directory")
					return
				}
				key := strings.TrimSpace(r.Header.Get("Idempotency-Key"))
				sess, err := s.st.CreateTemporarySession(r.Context(), hashToken(s.token+"\x00"+key), hashToken(string(rawBody)), s.tempWorkspaceRoot, body.Title, body.Model, s.actorOf(r))
				if errors.Is(err, session.ErrTemporarySessionRequestMismatch) {
					writeProblem(w, http.StatusUnprocessableEntity, "idempotency mismatch", "this operation key was used with different session input")
					return
				}
				if errors.Is(err, session.ErrTemporarySessionOwnerMismatch) {
					writeProblem(w, http.StatusForbidden, "workspace access denied", "this operation belongs to another API subject")
					return
				}
				if err != nil {
					writeProblem(w, http.StatusInternalServerError, "create failed", "temporary session could not be reserved")
					return
				}
				expected, pathErr := filepath.Abs(filepath.Join(s.tempWorkspaceRoot, sess.ID))
				actual, actualErr := filepath.Abs(sess.CWD)
				if pathErr != nil || actualErr != nil || filepath.Clean(expected) != filepath.Clean(actual) {
					writeProblem(w, http.StatusConflict, "workspace identity changed", "the temporary workspace root changed after the operation was recorded")
					return
				}
				if err := ensureTemporaryWorkspace(s.tempWorkspaceRoot, sess.ID); err != nil {
					writeProblem(w, http.StatusInternalServerError, "workspace unavailable", "temporary workspace could not be created safely")
					return
				}
				// Best effort: a failure only leaves the private section in Restricted Mode.
				_ = trustTemporaryWorkspaceRoot(s.tempWorkspaceRoot)
				writeJSON(w, http.StatusCreated, map[string]string{"id": sess.ID, "cwd": sess.CWD, "workspaceType": "temporary"})
				return
			}
			if body.WorkspaceType != "" {
				writeProblem(w, http.StatusBadRequest, "invalid workspace type", "workspaceType must be temporary or omitted")
				return
			}
			var id string
			var err error
			if body.Cwd == "" {
				id, err = s.st.CreateSession(r.Context(), body.Title, body.Cwd, body.Model)
			} else {
				id, err = s.st.CreateProjectSession(r.Context(), body.Title, body.Cwd, body.Model)
			}
			if err != nil {
				writeProblem(w, http.StatusBadRequest, "create failed", err.Error())
				return
			}
			writeJSON(w, http.StatusCreated, map[string]string{"id": id, "cwd": body.Cwd})
		default:
			writeProblem(w, http.StatusMethodNotAllowed, "method not allowed", "use GET or POST")
		}
	})
	mux.HandleFunc("/api/v1/sessions/{id}", s.sessionOwnerGuard(s.handleSessionItem))
	mux.HandleFunc("/api/v1/sessions/{id}/messages", s.sessionOwnerGuard(s.handleSessionMessages))
	mux.HandleFunc("/api/v1/sessions/{id}/messages/{seq}", s.sessionOwnerGuard(s.handleSessionMessageEdit))
	mux.HandleFunc("/api/v1/sessions/{id}/compact", s.sessionOwnerGuard(s.handleSessionCompact))
	mux.HandleFunc("/api/v1/sessions/{id}/usage", s.sessionOwnerGuard(s.handleSessionUsage))
	mux.HandleFunc("/api/v1/sessions/{id}/workspace-association", s.sessionOwnerGuard(s.handleSessionWorkspaceAssociation))
	mux.HandleFunc("/api/v1/sessions/{id}/model", s.sessionOwnerGuard(s.handleSessionModel))
	mux.HandleFunc("/api/v1/sessions/{id}/plan", s.sessionOwnerGuard(s.handleSessionPlan))
	mux.HandleFunc("/api/v1/sessions/{id}/plan/decision", s.sessionOwnerGuard(s.handleSessionPlanDecision))
	mux.HandleFunc("/api/v1/operations/{operation}/{key}", s.handleIdempotencyStatus)
	mux.HandleFunc("/api/v1/templates/{name}", s.handleTemplate)
	mux.HandleFunc("/api/v1/updates", s.handleUpdates)
	mux.HandleFunc("/api/v1/update", s.handleUpdateCheck)
	mux.HandleFunc("/api/v1/migrations", s.handleMigrations)
	mux.HandleFunc("/api/v1/migrate/apply", s.handleMigrateApply)
	mux.HandleFunc("/api/v1/ready", s.handleReady)
	mux.HandleFunc("/api/v1/restore", s.handleRestore)
	mux.HandleFunc("/api/v1/sessions/{id}/verify", s.sessionOwnerGuard(s.handleVerify))
	mux.HandleFunc("/api/v1/sessions/{id}/changes", s.sessionOwnerGuard(s.handleSessionChanges))
	mux.HandleFunc("/api/v1/sessions/{id}/checkpoints", s.sessionOwnerGuard(s.handleCheckpoints))
	mux.HandleFunc("/api/v1/sessions/{id}/revert", s.sessionOwnerGuard(s.handleRevert))
	mux.HandleFunc("/api/v1/sessions/{id}/rewind", s.sessionOwnerGuard(s.handleRewind))
	mux.HandleFunc("/api/v1/sessions/{id}/fork", s.sessionOwnerGuard(s.handleSessionFork))
	mux.HandleFunc("/api/v1/sessions/{id}/comments", s.sessionOwnerGuard(s.handleDiffComments))
	mux.HandleFunc("/api/v1/sessions/{id}/comments/{cid}", s.sessionOwnerGuard(s.handleDiffCommentItem))
	mux.HandleFunc("/api/v1/sessions/{id}/comments/{cid}/respond", s.sessionOwnerGuard(s.handleDiffCommentRespond))
	mux.HandleFunc("/api/v1/session", s.sessionOwnerGuard(func(w http.ResponseWriter, r *http.Request) {
		id := r.URL.Query().Get("id")
		if id == "" {
			writeJSON(w, http.StatusBadRequest, errMap(fmt.Errorf("id query parameter required")))
			return
		}
		exp, err := s.st.Export(r.Context(), id)
		if err != nil {
			writeJSON(w, http.StatusNotFound, errMap(err))
			return
		}
		writeJSON(w, http.StatusOK, exp)
	}))
	mux.HandleFunc("/api/v1/runs", s.handleRuns)
	mux.HandleFunc("/api/v1/runs/limits", s.handleRunLimits)
	mux.HandleFunc("/api/v1/runs/{id}", s.runOwnerGuard(s.handleRun))
	mux.HandleFunc("/api/v1/runs/{id}/intents", s.runOwnerGuard(s.handleRunIntents))
	mux.HandleFunc("/api/v1/runs/{id}/cancel", s.runOwnerGuard(s.handleRunCancel))
	mux.HandleFunc("/api/v1/runs/{id}/resume", s.runOwnerGuard(s.handleRunResume))
	mux.HandleFunc("/api/v1/runs/{id}/retry", s.runOwnerGuard(s.handleRunRetry))
	mux.HandleFunc("/api/v1/queue/run", s.handleQueueRun)
	mux.HandleFunc("/api/v1/logs", s.handleLogs)
	mux.HandleFunc("/api/v1/schedules/{id}", s.scheduleOwnerGuard(s.handleSchedule))
	mux.HandleFunc("/api/v1/schedules/{id}/trigger", s.scheduleOwnerGuard(s.handleScheduleTrigger))
	mux.HandleFunc("/api/v1/notifications/read-all", s.handleNotificationsReadAll)
	mux.HandleFunc("/api/v1/notifications/{id}", s.notificationOwnerGuard(s.handleNotificationDelete))
	mux.HandleFunc("/api/v1/reconcile", s.handleReconcile)
	mux.HandleFunc("/api/v1/trash/purge", s.handleTrashPurge)
	mux.HandleFunc("/api/v1/housekeeping", s.handleHousekeeping)
	mux.HandleFunc("/api/v1/sessions/{id}/trash", s.sessionOwnerGuard(s.handleSessionTrash))
	mux.HandleFunc("/api/v1/jobs", s.handleJobs)
	mux.HandleFunc("/api/v1/prompt", s.handlePrompt)
	mux.HandleFunc("/api/v1/inject", s.handleInject)
	mux.HandleFunc("/api/v1/cancel", s.handleCancel)
	mux.HandleFunc("/api/v1/status", s.handleStatus)
	mux.HandleFunc("/api/v1/events", s.handleEvents)
	mux.HandleFunc("/api/v1/events/history", s.handleEventsHistory)
	mux.HandleFunc("/api/v1/run-audits", s.handleRunAudits)
	mux.HandleFunc("/ui", s.handleUIPage)
	mux.HandleFunc("/api/v1/ui/login", s.handleUILogin)
	mux.HandleFunc("/api/v1/web/pairings", s.handleWebPairings)
	mux.HandleFunc("/api/v1/uploads", s.handleUploads)
	mux.HandleFunc("/api/v1/skills", s.handleSkills)
	mux.HandleFunc("/api/v1/commands", s.handleCommands)
	mux.HandleFunc("/api/v1/keymap", s.handleKeymap)
	mux.HandleFunc("/api/v1/hooks", s.handleHooks)
	mux.HandleFunc("/api/v1/mcp", s.handleMCP)
	mux.HandleFunc("/api/v1/mcp/auth", s.handleMCPAuth)
	mux.HandleFunc("/api/v1/rules", s.handleRules)
	mux.HandleFunc("/api/v1/memory", s.handleMemory)
	mux.HandleFunc("/api/v1/plugins", s.handlePlugins)
	mux.HandleFunc("/api/v1/workspace/trust", s.handleWorkspaceTrust)
	mux.HandleFunc("/api/v1/sandbox/status", s.handleSandboxStatus)
	mux.HandleFunc("/api/v1/plugins/marketplace", s.handlePluginMarketplace)
	mux.HandleFunc("/api/v1/plugins/marketplace/{id}/install", s.handlePluginMarketplaceInstall)
	mux.HandleFunc("/api/v1/plugins/marketplace/{id}/update", s.handlePluginMarketplaceUpdate)
	mux.HandleFunc("/api/v1/plugins/marketplace/{id}/enable", s.handlePluginMarketplaceEnable)
	mux.HandleFunc("/api/v1/plugins/marketplace/{id}/disable", s.handlePluginMarketplaceDisable)
	mux.HandleFunc("/api/v1/notify/webhook", s.handleNotifyWebhookSettings)
	mux.HandleFunc("/api/v1/attachments/render", s.handleAttachmentsRender)
	mux.HandleFunc("/api/v1/preview", s.handlePreview)
	mux.HandleFunc("/api/v1/screenshot", s.handleScreenshot)
	mux.HandleFunc("/api/v1/tools", s.handleTools)
	mux.HandleFunc("/api/v1/models", s.handleModels)
	mux.HandleFunc("/api/v1/models/refresh", s.handleModelsRefresh)
	mux.HandleFunc("/api/v1/providers", s.handleProviderPresets)
	mux.HandleFunc("/api/v1/providers/setup", s.handleProviderSetup)
	mux.HandleFunc("/api/v1/settings", s.handleSettings)
	mux.HandleFunc("/api/v1/settings/external-directories", s.handleExternalDirectories)
	mux.HandleFunc("/api/v1/credentials", s.handleCredentials)
	mux.HandleFunc("/api/v1/credentials/{provider}/{index}", s.handleCredential)
	mux.HandleFunc("/api/v1/ui/settings", s.handleUISettings)
	mux.HandleFunc("/api/v1/ui/news", s.handleUINews)
	mux.HandleFunc("/api/v1/profiles", s.handleProfiles)
	mux.HandleFunc("/api/v1/agents", s.handleAgents)
	mux.HandleFunc("/api/v1/agents/{name}", s.handleAgentItem)
	mux.HandleFunc("/api/v1/agents/{name}/duplicate", s.handleAgentDuplicate)
	mux.HandleFunc("/api/v1/projects", s.handleProjects)
	mux.HandleFunc("/api/v1/projects/favorite", s.handleProjectFavorite)
	mux.HandleFunc("/api/v1/projects/new", s.handleProjectNew)
	mux.HandleFunc("/api/v1/projects/scan", s.handleProjectScan)
	mux.HandleFunc("/api/v1/open-in-editor", s.handleOpenInEditor)
	mux.HandleFunc("/api/v1/handover", s.handleHandover)
	mux.HandleFunc("/api/v1/sessions/{id}/handover", s.sessionOwnerGuard(s.handleSessionHandover))
	mux.HandleFunc("/api/v1/sessions/{id}/memory-suggestions", s.sessionOwnerGuard(s.handleMemorySuggestions))
	mux.HandleFunc("/api/v1/sessions/{id}/context", s.sessionOwnerGuard(s.handleSessionContext))
	mux.HandleFunc("/api/v1/sessions/import/claude-code", s.handleImportClaudeCode)
	mux.HandleFunc("/api/v1/fs", s.handleFS)
	mux.HandleFunc("/api/v1/fs/image", s.handleFSImage)
	mux.HandleFunc("/api/v1/fs/tree", s.handleFSTree)
	mux.HandleFunc("/api/v1/fs/operations", s.handleFSOperations)
	mux.HandleFunc("/api/v1/files", s.handleFS)
	mux.HandleFunc("/api/v1/files/content", s.handleFilesContent)
	mux.HandleFunc("/api/v1/files/tree", s.handleFilesTree)
	mux.HandleFunc("/api/v1/files/history", s.handleFilesHistory)
	mux.HandleFunc("/api/v1/files/history/restore", s.handleFilesHistoryRestore)
	mux.HandleFunc("/api/v1/terminals", s.handleTerminals)
	mux.HandleFunc("/api/v1/terminals/{id}", s.handleTerminalSession)
	mux.HandleFunc("/api/v1/terminals/{id}/input", s.handleTerminalInput)
	mux.HandleFunc("/api/v1/terminals/{id}/input-status/{key}", s.handleTerminalInputStatus)
	mux.HandleFunc("/api/v1/terminals/{id}/resize", s.handleTerminalResize)
	mux.HandleFunc("/api/v1/git/stage", s.handleGitStage)
	mux.HandleFunc("/api/v1/git/stage-hunks", s.handleGitStageHunks)
	mux.HandleFunc("/api/v1/git/stage-preview", s.handleGitStagePreview)
	mux.HandleFunc("/api/v1/git/status", s.handleGitStatus)
	mux.HandleFunc("/api/v1/git/history", s.handleGitHistory)
	mux.HandleFunc("/api/v1/git/file-history", s.handleGitFileHistory)
	mux.HandleFunc("/api/v1/git/branch-admin", s.handleGitBranchAdmin)
	mux.HandleFunc("/api/v1/git/show", s.handleGitShow)
	mux.HandleFunc("/api/v1/git/branches", s.handleGitBranches)
	mux.HandleFunc("/api/v1/git/action", s.handleGitAction)
	mux.HandleFunc("/api/v1/git/commit", s.handleGitCommit)
	mux.HandleFunc("/api/v1/github", s.handleGitHub)
	mux.HandleFunc("/api/v1/github/prs", s.handleGitHubPRs)
	mux.HandleFunc("/api/v1/github/releases", s.handleGitHubReleases)
	mux.HandleFunc("/api/v1/github/issue", s.handleGitHubIssueView)
	mux.HandleFunc("/api/v1/github/branch", s.handleGitHubBranch)
	mux.HandleFunc("/api/v1/github/pr", s.handleGitHubPR)
	mux.HandleFunc("/api/v1/github/pr/diff", s.handleGitHubPRDiff)
	mux.HandleFunc("/api/v1/github/pr/review-prompt", s.handleGitHubReviewPrompt)
	mux.HandleFunc("/api/v1/github/pr/fix-prompt", s.handleGitHubFixPrompt)
	mux.HandleFunc("/api/v1/github/pr/comments", s.handleGitHubPRComments)
	mux.HandleFunc("/api/v1/terminal", s.handleTerminal)
	mux.HandleFunc("/api/v1/worktrees/{name}", s.handleWorktree)
	mux.HandleFunc("/api/v1/changes", s.handleChanges)
	mux.HandleFunc("/api/v1/diff", s.handleDiff)
	mux.HandleFunc("/api/v1/approvals", s.handleApprovals)
	mux.HandleFunc("/api/v1/approvals/{id}", s.approvalOwnerGuard(s.handleApprovalGet))
	mux.HandleFunc("/api/v1/approvals/{id}/{action}", s.approvalOwnerGuard(s.handleApprovalAction))
	mux.HandleFunc("/api/v1/questions", s.handleQuestions)
	mux.HandleFunc("/api/v1/questions/{id}/answer", s.handleQuestionAnswer)
	mux.HandleFunc("/api/v1/push/vapid-public-key", s.handlePushVAPIDPublicKey)
	mux.HandleFunc("/api/v1/push/subscriptions", s.handlePushSubscriptions)
	mux.HandleFunc("/api/v1/push/subscriptions/{id}", s.handlePushSubscriptionItem)
	mux.HandleFunc("/api/v1/push/test", s.handlePushTest)
	s.registerMonitorRoutes(mux)
}

// idempotency implements SQLite-backed Idempotency-Key handling for POSTs
// (v3.1): scope = method+path+server token+caller, TTL 24h. Scoping by caller
// keeps two browser sessions, an API token, a tailnet session and the operator
// token from replaying each other's stored response when they reuse the same
// Idempotency-Key on the same path. A repeated key with the same body from the
// same caller replays the stored response; a different body is 422; a concurrent
// in-flight request is 409. Server errors are not cached so a retry may run.
// Entries written before caller scoping existed no longer match and expire with
// the 24h TTL.
func (s *server) idempotency(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		key := strings.TrimSpace(r.Header.Get("Idempotency-Key"))
		if r.Method == http.MethodPost && r.URL.Path == "/api/v1/restore" && isSQLiteBackupMediaType(r.Header.Get("Content-Type")) {
			if s.ledger == nil || key == "" {
				next.ServeHTTP(w, r)
				return
			}
			s.idempotencyRestoreUpload(w, r, next, key)
			return
		}
		// Pairing links are single-use operator capabilities: a replayed response
		// would hand the cached link to any caller that knows the key, so the
		// endpoint never goes through the idempotency cache.
		if s.ledger == nil || r.Method != http.MethodPost || key == "" || r.URL.Path == "/api/v1/web/pairings" {
			next.ServeHTTP(w, r)
			return
		}
		if r.URL.Path == "/api/v1/teams/run" {
			r.Body = http.MaxBytesReader(w, r.Body, 128<<10)
		}
		if r.URL.Path == "/api/v1/uploads" {
			// Bound the buffered copy so an oversized upload is rejected before
			// it is held in memory; the handler re-checks the exact limit.
			r.Body = http.MaxBytesReader(w, r.Body, maxUploadBytes+1)
		}
		raw, err := io.ReadAll(r.Body)
		if err != nil {
			var tooLarge *http.MaxBytesError
			if errors.As(err, &tooLarge) {
				writeProblem(w, http.StatusRequestEntityTooLarge, "request too large", "the request body exceeds the limit for this endpoint")
				return
			}
			writeProblem(w, http.StatusBadRequest, "invalid body", err.Error())
			return
		}
		r.Body = io.NopCloser(bytes.NewReader(raw))
		if r.URL.Path == "/api/v1/inject" {
			var body injectRequest
			if json.Unmarshal(raw, &body) == nil && strings.TrimSpace(body.Session) != "" {
				if _, _, ok := s.activeInjectTarget(w, r, body.Session, body.RunID); !ok {
					return
				}
			}
		}
		workflowRoot := ""
		triggerRoot := ""
		if r.URL.Path == "/api/v1/triggers" && r.Method == http.MethodPost {
			root, _, ok := s.resolveTriggerWorkspace(w, r)
			if !ok {
				return
			}
			triggerRoot = root
			r = r.WithContext(context.WithValue(r.Context(), triggerWorkspaceContextKey{}, root))
		}
		if strings.HasPrefix(r.URL.Path, "/api/v1/workflows/") && strings.HasSuffix(r.URL.Path, "/run") {
			// Workflow runs use the process cwd, including when replaying a dry run.
			root, err := os.Getwd()
			if err != nil {
				writeProblem(w, http.StatusInternalServerError, "workflows unavailable", err.Error())
				return
			}
			if !s.requireWorkspaceSession(w, r, root, r.URL.Query().Get("sessionID")) {
				return
			}
			workflowRoot = root
			r = r.WithContext(context.WithValue(r.Context(), workflowWorkspaceContextKey{}, root))
		}
		if r.URL.Path == "/api/v1/isolate" {
			if !s.requireAdmin(w, r) || !s.authorizeIdempotentWorkspaceRequest(w, r, r.URL.Path, raw) {
				return
			}
		}
		if r.Context().Err() == nil {
			if r.URL.Path == "/api/v1/schedules" && !s.authorizeIdempotentScheduleRequest(w, r, raw) {
				return
			}
			for _, suffix := range []string{"/trigger", "/cancel"} {
				if !strings.HasPrefix(r.URL.Path, "/api/v1/schedules/") || !strings.HasSuffix(r.URL.Path, suffix) {
					continue
				}
				id := strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/api/v1/schedules/"), suffix)
				if strings.Contains(id, "/") {
					writeProblem(w, http.StatusNotFound, "not found", "no schedule")
					return
				}
				if !s.authorizeSchedule(w, r, id) {
					return
				}
			}
			if r.URL.Path == "/api/v1/queue/run" && !s.requireAdmin(w, r) {
				return
			}
			if (r.URL.Path == "/api/v1/backup" || r.URL.Path == "/api/v1/migrate/apply" || r.URL.Path == "/api/v1/notifications/read-all" || r.URL.Path == "/api/v1/reconcile" || r.URL.Path == "/api/v1/recovery" || r.URL.Path == "/api/v1/teams/run") && !s.requireAdmin(w, r) {
				return
			}
			if strings.HasPrefix(r.URL.Path, "/api/v1/notifications/") && strings.HasSuffix(r.URL.Path, "/read") {
				id := strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/api/v1/notifications/"), "/read")
				if strings.Contains(id, "/") || !s.authorizeNotification(w, r, id) {
					if strings.Contains(id, "/") {
						writeProblem(w, http.StatusNotFound, "not found", "no notification")
					}
					return
				}
			}
			if strings.HasPrefix(r.URL.Path, "/api/v1/approvals/") {
				id := strings.TrimPrefix(r.URL.Path, "/api/v1/approvals/")
				if strings.Contains(id, "/") {
					id = strings.SplitN(id, "/", 2)[0]
				}
				if !s.authorizeApproval(w, r, id) {
					return
				}
			}
			for _, suffix := range []string{"/input", "/resize"} {
				if !strings.HasPrefix(r.URL.Path, "/api/v1/terminals/") || !strings.HasSuffix(r.URL.Path, suffix) {
					continue
				}
				id := strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/api/v1/terminals/"), suffix)
				if strings.Contains(id, "/") {
					writeProblem(w, http.StatusNotFound, "not found", "no terminal")
					return
				}
				if !s.authorizeTerminal(w, r, id) {
					return
				}
			}
			for _, route := range []struct{ prefix, suffix string }{
				{"/api/v1/runs/", "/cancel"},
				{"/api/v1/runs/", "/stop"},
				{"/api/v1/runs/", "/resume"},
				{"/api/v1/runs/", "/retry"},
				{"/api/v1/queue/", "/cancel"},
			} {
				if !strings.HasPrefix(r.URL.Path, route.prefix) || !strings.HasSuffix(r.URL.Path, route.suffix) {
					continue
				}
				id := strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, route.prefix), route.suffix)
				if strings.Contains(id, "/") {
					writeProblem(w, http.StatusNotFound, "not found", "no run")
					return
				}
				if !s.authorizeRun(w, r, id) {
					return
				}
			}
		}
		if (r.URL.Path == "/api/v1/terminals" || r.URL.Path == "/api/v1/prompt" || r.URL.Path == "/api/v1/parallel" || r.URL.Path == "/api/v1/teams/run" || strings.HasPrefix(r.URL.Path, "/api/v1/git/")) && !s.authorizeIdempotentWorkspaceRequest(w, r, r.URL.Path, raw) {
			return
		}
		sum := sha256.Sum256(raw)
		reqHash := hex.EncodeToString(sum[:])
		scope := r.Method + " " + r.URL.Path + "|" + hashToken(s.token) + "|" + idempotencyCaller(r)
		now := time.Now().UnixMilli()

		// The safety record must settle even if the client aborts mid-request.
		// Otherwise a half-stored claim stays pending, blocking retries and
		// hiding the outcome from /operations for the whole TTL.
		settle, cancelSettle := context.WithTimeout(context.WithoutCancel(r.Context()), 10*time.Second)
		defer cancelSettle()
		if r.Context().Err() != nil {
			writeProblem(w, http.StatusServiceUnavailable, "idempotency state unavailable", "the request was not executed because its safety record could not be stored")
			return
		}
		claimed, cerr := s.ledger.IdemClaim(settle, scope, key, reqHash, now)
		if cerr != nil {
			writeProblem(w, http.StatusServiceUnavailable, "idempotency state unavailable", "the request was not executed because its safety record could not be stored")
			return
		}
		if !claimed {
			rec, gerr := s.ledger.IdemGet(r.Context(), scope, key, now)
			if gerr != nil {
				writeProblem(w, http.StatusServiceUnavailable, "idempotency state unavailable", "the request was not executed because its safety record could not be checked")
				return
			}
			if rec != nil {
				switch {
				case rec.Status == run.StatusPending:
					writeProblem(w, http.StatusConflict, "in progress", "a request with this Idempotency-Key is already running")
					return
				case rec.ReqHash != reqHash:
					writeProblem(w, http.StatusUnprocessableEntity, "idempotency mismatch", "this Idempotency-Key was used with a different request body")
					return
				default:
					code, _ := strconv.Atoi(rec.Status)
					if code == 0 {
						code = http.StatusOK
					}
					if r.URL.Path == "/api/v1/sessions" && !s.authorizeTemporarySessionResult(w, r, code, rec.Response) {
						return
					}
					if workflowRoot != "" {
						var cached workflowReplayResult
						if err := json.Unmarshal([]byte(rec.Response), &cached); err != nil || cached.Workspace == "" || cached.Response == "" {
							// Legacy entries have no verifiable workspace. Keep the record:
							// deleting or changing its scope could execute an operation twice.
							writeProblem(w, http.StatusConflict, "workflow replay unavailable", "the stored workflow workspace could not be checked")
							return
						}
						if !s.requireWorkspaceSession(w, r, cached.Workspace, r.URL.Query().Get("sessionID")) {
							return
						}
						rec.Response = cached.Response
					}
					if triggerRoot != "" {
						var cached triggerReplayResult
						if err := json.Unmarshal([]byte(rec.Response), &cached); err != nil || cached.Workspace == "" || cached.Response == "" {
							// Preserve unverifiable legacy records to avoid executing a mutation twice.
							writeProblem(w, http.StatusConflict, "trigger replay unavailable", "the stored trigger workspace could not be checked")
							return
						}
						if !s.requireWorkspaceSession(w, r, cached.Workspace, r.URL.Query().Get("sessionID")) {
							return
						}
						rec.Response = cached.Response
					}
					w.Header().Set("Content-Type", "application/json")
					w.Header().Set("Idempotent-Replay", "true")
					w.WriteHeader(code)
					_, _ = io.WriteString(w, rec.Response)
					return
				}
			}
			writeProblem(w, http.StatusServiceUnavailable, "idempotency state unavailable", "the request was not executed because its safety record is missing")
			return
		}

		if r.Context().Err() != nil {
			_ = s.ledger.IdemDelete(settle, scope, key)
			return
		}

		cw := &captureWriter{ResponseWriter: w}
		next.ServeHTTP(cw, r)
		if cw.status == 0 {
			if r.Context().Err() != nil {
				// The handler gave up before producing an outcome (the prompt
				// path returns silently when the client vanishes while waiting
				// for a slot). Nothing ran, so do not record an empty success.
				_ = s.ledger.IdemDelete(settle, scope, key)
				return
			}
			cw.status = http.StatusOK
		}
		// The handler has already decided the outcome. Persist it even when the
		// client vanished mid-response, or the key stays pending and every retry
		// gets 409 while /operations cannot report the stored result.
		// A 4xx produced after the cancel is not an outcome: handlers see the
		// canceled ctx as a DB/lock error (404/400) without doing any work, and
		// storing it would poison the key for the whole TTL.
		if cw.status < 500 && (cw.status < 400 || r.Context().Err() == nil) {
			response := cw.buf.String()
			if triggerRoot != "" {
				cached, _ := json.Marshal(triggerReplayResult{Workspace: triggerRoot, Response: response})
				response = string(cached)
			}
			if workflowRoot != "" {
				cached, _ := json.Marshal(workflowReplayResult{Workspace: workflowRoot, Response: response})
				response = string(cached)
			}
			_ = s.ledger.IdemComplete(settle, scope, key, cw.status, response)
		} else {
			_ = s.ledger.IdemDelete(settle, scope, key)
		}
	})
}

// idempotencyRestoreUpload hashes a streamed SQLite restore body to a temporary
// file before claiming its key. The normal JSON idempotency middleware buffers
// bodies in memory, which is unsuitable for backups up to 2 GiB.
func (s *server) idempotencyRestoreUpload(w http.ResponseWriter, r *http.Request, next http.Handler, key string) {
	if !s.requireAdmin(w, r) {
		return
	}
	if r.ContentLength > maxBackupUploadBytes {
		writeProblem(w, http.StatusRequestEntityTooLarge, "backup too large", "uploaded backups are limited to 2 GiB")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxBackupUploadBytes)
	f, err := os.CreateTemp("", "createcode-restore-idem-*.db")
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "restore unavailable", "temporary storage is unavailable")
		return
	}
	tmpPath := f.Name()
	defer os.Remove(tmpPath)
	digest := sha256.New()
	bytesWritten, err := io.Copy(io.MultiWriter(f, digest), r.Body)
	if err != nil {
		_ = f.Close()
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			writeProblem(w, http.StatusRequestEntityTooLarge, "backup too large", "uploaded backups are limited to 2 GiB")
			return
		}
		writeProblem(w, http.StatusBadRequest, "backup upload interrupted", "the selected backup could not be read completely")
		return
	}
	if bytesWritten == 0 {
		_ = f.Close()
		writeProblem(w, http.StatusBadRequest, "empty backup", "select a SQLite backup file")
		return
	}
	if err := f.Close(); err != nil {
		writeProblem(w, http.StatusInternalServerError, "restore unavailable", "temporary storage could not be closed")
		return
	}

	requestHash := sha256.New()
	_, _ = io.WriteString(requestHash, "createcode-restore-upload-v1\x00")
	_, _ = io.WriteString(requestHash, r.URL.Query().Encode())
	_, _ = requestHash.Write([]byte{0})
	_, _ = requestHash.Write(digest.Sum(nil))
	reqHash := hex.EncodeToString(requestHash.Sum(nil))
	scope := r.Method + " " + r.URL.Path + "|" + hashToken(s.token) + "|" + idempotencyCaller(r)
	now := time.Now().UnixMilli()
	settle, cancelSettle := context.WithTimeout(context.WithoutCancel(r.Context()), 10*time.Second)
	defer cancelSettle()
	if r.Context().Err() != nil {
		writeProblem(w, http.StatusServiceUnavailable, "idempotency state unavailable", "the request was not executed because its safety record could not be stored")
		return
	}
	claimed, err := s.ledger.IdemClaim(settle, scope, key, reqHash, now)
	if err != nil {
		writeProblem(w, http.StatusServiceUnavailable, "idempotency state unavailable", "the request was not executed because its safety record could not be stored")
		return
	}
	if !claimed {
		rec, err := s.ledger.IdemGet(r.Context(), scope, key, now)
		if err != nil {
			writeProblem(w, http.StatusServiceUnavailable, "idempotency state unavailable", "the request was not executed because its safety record could not be checked")
			return
		}
		if rec == nil {
			writeProblem(w, http.StatusServiceUnavailable, "idempotency state unavailable", "the request was not executed because its safety record is missing")
			return
		}
		switch {
		case rec.Status == run.StatusPending:
			writeProblem(w, http.StatusConflict, "in progress", "a request with this Idempotency-Key is already running")
		case rec.ReqHash != reqHash:
			writeProblem(w, http.StatusUnprocessableEntity, "idempotency mismatch", "this Idempotency-Key was used with a different restore destination or backup")
		default:
			code, _ := strconv.Atoi(rec.Status)
			if code == 0 {
				code = http.StatusOK
			}
			w.Header().Set("Content-Type", "application/json")
			w.Header().Set("Idempotent-Replay", "true")
			w.WriteHeader(code)
			_, _ = io.WriteString(w, rec.Response)
		}
		return
	}
	if r.Context().Err() != nil {
		_ = s.ledger.IdemDelete(settle, scope, key)
		return
	}
	staged, err := os.Open(tmpPath)
	if err != nil {
		_ = s.ledger.IdemDelete(settle, scope, key)
		writeProblem(w, http.StatusInternalServerError, "restore unavailable", "the staged upload could not be reopened")
		return
	}
	defer staged.Close()
	r.Body = staged
	r.ContentLength = bytesWritten
	cw := &captureWriter{ResponseWriter: w}
	next.ServeHTTP(cw, r)
	if cw.status == 0 {
		cw.status = http.StatusOK
	}
	if cw.status < 500 && (cw.status < 400 || r.Context().Err() == nil) {
		_ = s.ledger.IdemComplete(settle, scope, key, cw.status, cw.buf.String())
	} else {
		_ = s.ledger.IdemDelete(settle, scope, key)
	}
}

func isSQLiteBackupMediaType(value string) bool {
	mediaType, _, err := mime.ParseMediaType(value)
	return err == nil && mediaType == "application/vnd.sqlite3"
}

// workflowReplayResult retains authorization context only in the ledger, without
// changing the public response or the operation's idempotency scope.
type workflowReplayResult struct {
	Workspace string `json:"workflowWorkspace"`
	Response  string `json:"workflowResponse"`
}

// workflowWorkspaceContextKey pins execution to the workspace authorized and
// retained by idempotency, even if the process cwd changes before dispatch.
type workflowWorkspaceContextKey struct{}

// Trigger cache entries retain the actual process workspace, not the query cwd.
type triggerReplayResult struct {
	Workspace string `json:"triggerWorkspace"`
	Response  string `json:"triggerResponse"`
}

type triggerWorkspaceContextKey struct{}

// requestID echoes the caller's X-Request-Id or generates one, so every response
// carries a correlation id.
func (s *server) requestID(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := strings.TrimSpace(r.Header.Get("X-Request-Id"))
		if id == "" {
			id = newRequestID()
		}
		w.Header().Set("X-Request-Id", id)
		w.Header().Set("X-API-Version", apiVersion)
		next.ServeHTTP(w, r)
	})
}

// authInfo is the authenticated subject + scopes for a request.
type authInfo struct {
	subject string
	scopes  map[string]bool
	// operator is true only for the configured server (settings) token. It is
	// not the admin scope: stored API tokens may carry that scope for
	// workflows, isolate and parallel runs and must stay confined to their own
	// temporary workspaces.
	operator bool
	// access records operator use of other subjects' temporary sessions for
	// this request. It is nil for contexts built outside authorize (tests).
	access *crossAccess
}

type authCtxKey struct{}

func authFrom(ctx context.Context) (authInfo, bool) {
	v, ok := ctx.Value(authCtxKey{}).(authInfo)
	return v, ok
}

// originGuard rejects cross-site browser requests (CSRF/DNS rebinding) when an
// Origin header is present and not the request host or loopback. Requests
// without an Origin (CLI, curl) are allowed.
func (s *server) originGuard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		origin := r.Header.Get("Origin")
		if origin != "" && !originAllowed(origin, r.Host, r.Header.Get("Authorization") != "") {
			writeProblem(w, http.StatusForbidden, "origin not allowed", "cross-origin requests are not permitted")
			return
		}
		next.ServeHTTP(w, r)
	})
}

// originAllowed accepts same-origin requests, plus loopback origins from clients
// that authenticate with a bearer token. Cookie-authenticated requests must match
// host:port exactly: cookies ignore ports, so allowing any loopback port would let
// another local page drive the UI session (CSRF).
func originAllowed(origin, host string, bearer bool) bool {
	u, err := url.Parse(origin)
	if err != nil {
		return false
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return false
	}
	if u.Host == host {
		return true
	}
	if !bearer {
		return false
	}
	switch u.Hostname() {
	case "127.0.0.1", "localhost", "::1":
		return true
	}
	return false
}

// authorize requires a bearer token or a browser session on every endpoint
// (including /health) when a token is configured. The configured token is the
// admin fallback; other tokens are looked up in api_tokens by secret hash and
// carry scopes. Browser requests use a session cookie minted by a token login, a
// pairing link or a tailnet WhoIs check. With no token the handler is a no-op
// open server; serveCmd refuses to start without a token.
func (s *server) authorize(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// In-process dispatch from /desktop-api/* already resolved the session.
		// The key cannot be set by a client because it is unexported and every
		// external request starts from a fresh server context.
		if info, ok := internalAuthFrom(r.Context()); ok {
			info.access = newCrossAccess(w, r)
			next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), authCtxKey{}, info)))
			return
		}
		if s.token == "" {
			if s.localIPC {
				info := authInfo{subject: "local-windows-user", scopes: scopeSet("read write approve admin")}
				next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), authCtxKey{}, info)))
				return
			}
			next.ServeHTTP(w, r)
			return
		}
		// The UI login and the login page are public: the page prompts for a
		// token and POSTs it to /api/v1/ui/login, which validates it itself.
		// Share links are public read-only capabilities keyed by their token.
		if r.URL.Path == "/ui" || r.URL.Path == "/api/v1/ui/login" || publicSharePath(r.URL.Path) {
			next.ServeHTTP(w, r)
			return
		}
		if got := tokenFromRequest(r); got != "" {
			info := authInfo{subject: "admin", scopes: scopeSet("read write approve admin"), access: newCrossAccess(w, r)}
			authed := false
			if subtle.ConstantTimeCompare([]byte(got), []byte(s.token)) == 1 {
				info.operator = true
				authed = true
			} else if s.st != nil {
				if subject, scopes, ok, err := s.st.LookupAPIToken(r.Context(), hashToken(got)); err == nil && ok {
					info = authInfo{subject: subject, scopes: scopeSet(scopes), access: info.access}
					authed = true
				}
			}
			if !authed {
				w.Header().Set("WWW-Authenticate", `Bearer realm="createcode"`)
				writeProblem(w, http.StatusUnauthorized, "unauthorized", "a valid bearer token is required")
				return
			}
			next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), authCtxKey{}, info)))
			return
		}
		if s.sessions != nil {
			if id := sessionCookieValue(r); id != "" {
				view, ok := s.sessions.Lookup(id, listenerKindFrom(r.Context()), tailnetLoginFrom(r.Context()))
				if ok {
					// Cookie credentials are ambient: unsafe requests need the
					// exact same origin and the session's CSRF token.
					if unsafeMethod(r.Method) && !csrfValid(r, view.csrf) {
						writeProblem(w, http.StatusForbidden, "csrf check failed", "the request origin or CSRF token is invalid")
						return
					}
					info := view.info
					info.access = newCrossAccess(w, r)
					next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), authCtxKey{}, info)))
					return
				}
			}
		}
		w.Header().Set("WWW-Authenticate", `Bearer realm="createcode"`)
		writeProblem(w, http.StatusUnauthorized, "unauthorized", "a valid bearer token is required")
	})
}

// rateLimit enforces the per-subject request rate; over the limit is 429 with
// Retry-After. With no authenticated subject (open server) it is a no-op.
func (s *server) rateLimit(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if s.rate == nil {
			next.ServeHTTP(w, r)
			return
		}
		info, ok := authFrom(r.Context())
		if !ok {
			next.ServeHTTP(w, r)
			return
		}
		if !s.rate.allow(info.subject, time.Now()) {
			w.Header().Set("Retry-After", strconv.Itoa(int(s.rate.window.Seconds())))
			writeProblemCode(w, http.StatusTooManyRequests, "rate_limited", "too many requests")
			return
		}
		next.ServeHTTP(w, r)
	})
}

// requireScope enforces the scope for a request's method (GET=read, POST=write).
// With no authenticated subject (open server) it is a no-op.
func (s *server) requireScope(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		info, ok := authFrom(r.Context())
		if !ok {
			next.ServeHTTP(w, r)
			return
		}
		need := scopeForRequest(r)
		if need == "" || info.scopes[need] {
			next.ServeHTTP(w, r)
			return
		}
		writeProblemCode(w, http.StatusForbidden, "insufficient_scope", "this token lacks the "+need+" scope")
	})
}

// requireAdmin reports whether the caller holds the admin scope, writing 403
// and returning false otherwise. The open (token-less) server is trusted
// (loopback only) and allowed, matching requireScope.
func (s *server) requireAdmin(w http.ResponseWriter, r *http.Request) bool {
	info, ok := authFrom(r.Context())
	if !ok {
		return true
	}
	if info.scopes["admin"] {
		return true
	}
	writeProblemCode(w, http.StatusForbidden, "insufficient_scope", "this endpoint requires the admin scope")
	return false
}

// actorOf returns the authenticated subject for audit, or "" for the open
// (unauthenticated) server.
func (s *server) actorOf(r *http.Request) string {
	if info, ok := authFrom(r.Context()); ok {
		return info.subject
	}
	return ""
}

// requireIdempotencyKey reports whether a mutating request carries an
// Idempotency-Key, writing 400 and returning false when it does not.
func requireIdempotencyKey(w http.ResponseWriter, r *http.Request) bool {
	if strings.TrimSpace(r.Header.Get("Idempotency-Key")) == "" {
		writeProblem(w, http.StatusBadRequest, "idempotency key required", r.Method+" "+r.URL.Path+" requires an Idempotency-Key header")
		return false
	}
	return true
}

func scopeForRequest(r *http.Request) string {
	switch r.Method {
	case http.MethodGet, http.MethodHead:
		return "read"
	case http.MethodPost, http.MethodPatch, http.MethodPut, http.MethodDelete:
		if r.URL.Path == "/mcp" {
			return "read"
		}
		if strings.HasPrefix(r.URL.Path, "/api/v1/approvals") {
			return "approve"
		}
		return "write"
	default:
		return ""
	}
}

func scopeSet(scopes string) map[string]bool {
	out := map[string]bool{}
	for _, s := range strings.FieldsFunc(scopes, func(r rune) bool { return r == ' ' || r == ',' }) {
		out[s] = true
	}
	return out
}

func hashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// idempotencyCaller returns a stable, non-secret discriminator for the caller
// authenticated by authorize (which wraps the idempotency middleware), so cache
// entries can never cross callers. Bearer credentials map to the operator or the
// API token subject; browser sessions map to the store's already-hashed session
// ID plus the tailnet login that bound it; an unauthenticated open-loopback
// request falls back to "anon". The combined identity is sha256-hashed so no
// subject, session ID, or tailnet login is written to the ledger in clear.
func idempotencyCaller(r *http.Request) string {
	identity := "anon"
	switch {
	case idempotencyCallerFrom(r.Context()) != "":
		// /desktop-api/request dispatches a browser session in process without
		// its cookie and authenticates it as the operator; the handler records
		// which browser session sent it (see webSessionCaller).
		identity = idempotencyCallerFrom(r.Context())
	case tokenFromRequest(r) != "":
		// Mirror authorize: a bearer header takes precedence over a cookie.
		if info, ok := authFrom(r.Context()); ok {
			identity = idempotencySubject(info)
		} else {
			identity = "subject"
		}
	case sessionCookieValue(r) != "":
		// sessionKey hashes the raw cookie value exactly as the session store
		// does, so the ledger only ever sees the stored identifier.
		identity = "session:" + sessionKey(sessionCookieValue(r))
		if login := tailnetLoginFrom(r.Context()); login != "" {
			identity += ":tailnet:" + login
		}
	default:
		if info, ok := authFrom(r.Context()); ok {
			// In-process desktop dispatch and the local-IPC user resolve here.
			identity = idempotencySubject(info)
		}
	}
	return hashIdempotencyIdentity(identity)
}

func hashIdempotencyIdentity(identity string) string {
	sum := sha256.Sum256([]byte(identity))
	return hex.EncodeToString(sum[:])
}

// idempotencyScope is the Idempotency-Key cache scope for a POST to path by
// the caller of r. Status readers must use it too, or they would look up the
// scope written before caller scoping and never find the record.
func (s *server) idempotencyScope(r *http.Request, path string) string {
	return "POST " + path + "|" + hashToken(s.token) + "|" + idempotencyCaller(r)
}

func idempotencySubject(info authInfo) string {
	if info.operator {
		return "operator"
	}
	return "subject:" + info.subject
}

// tokenFromRequest reads the bearer token from the Authorization header. Browser
// sessions are not bearer credentials; authorize resolves them from the session
// cookie, so the raw token never becomes a cookie value.
func tokenFromRequest(r *http.Request) string {
	return bearerToken(r)
}

// identityForToken maps a token to its identity: the configured server token is
// the operator, and every other token is a stored API token with its own
// subject and scopes.
func (s *server) identityForToken(r *http.Request, tok string) (authInfo, bool) {
	if tok == "" {
		return authInfo{}, false
	}
	if s.token != "" && subtle.ConstantTimeCompare([]byte(tok), []byte(s.token)) == 1 {
		return operatorAuthInfo(), true
	}
	if s.st != nil {
		if subject, scopes, ok, err := s.st.LookupAPIToken(r.Context(), hashToken(tok)); err == nil && ok {
			return authInfo{subject: subject, scopes: scopeSet(scopes)}, true
		}
	}
	return authInfo{}, false
}

// handleUILogin validates a token and mints a browser session. The cookie
// carries a random session ID, never the token itself.
func (s *server) handleUILogin(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeProblem(w, http.StatusMethodNotAllowed, "method not allowed", "use POST")
		return
	}
	// Login has no session yet, so only the origin rule applies.
	if !requireSameOrigin(r) {
		writeProblem(w, http.StatusForbidden, "origin not allowed", "a same-origin login request is required")
		return
	}
	var body struct {
		Token string `json:"token"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeProblem(w, http.StatusBadRequest, "invalid body", "invalid JSON body")
		return
	}
	ip := clientIP(r)
	if s.login.blocked(ip, time.Now()) {
		w.Header().Set("Retry-After", "60")
		writeProblem(w, http.StatusTooManyRequests, "too many attempts", "too many failed logins; try again later")
		return
	}
	info, ok := s.identityForToken(r, strings.TrimSpace(body.Token))
	if !ok {
		s.login.allow(ip, time.Now())
		w.Header().Set("WWW-Authenticate", `Bearer realm="createcode"`)
		writeProblem(w, http.StatusUnauthorized, "unauthorized", "invalid token")
		return
	}
	if s.sessions == nil {
		writeProblem(w, http.StatusInternalServerError, "sessions unavailable", "browser sessions are not configured")
		return
	}
	id, _, err := s.sessions.Mint(info, "token", listenerKindFrom(r.Context()), tailnetLoginFrom(r.Context()))
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "sessions unavailable", "a browser session could not be created")
		return
	}
	s.setSessionCookie(w, r, id)
	w.WriteHeader(http.StatusNoContent)
}

// handleUIPage serves a minimal login page for the cookie-based UI.
func (s *server) handleUIPage(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeProblem(w, http.StatusMethodNotAllowed, "method not allowed", "use GET")
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = io.WriteString(w, uiPageHTML)
}

const uiPageHTML = `<!doctype html><html><head><meta charset="utf-8"><title>createcode</title></head>
<body style="font-family:system-ui;max-width:32rem;margin:4rem auto">
<h1>createcode</h1>
<p>Enter your API token to continue.</p>
<form onsubmit="login(event)">
<input id="t" type="password" placeholder="token" style="width:100%;padding:.5rem">
<button style="margin-top:.5rem;padding:.5rem 1rem">Sign in</button>
</form>
<p id="m"></p>
<script>
async function login(e){e.preventDefault();
 const r=await fetch('/api/v1/ui/login',{method:'POST',headers:{'Content-Type':'application/json'},body:JSON.stringify({token:document.getElementById('t').value})});
 document.getElementById('m').textContent = r.ok ? 'Signed in.' : 'Invalid token.';
}
</script></body></html>`

func bearerToken(r *http.Request) string {
	h := r.Header.Get("Authorization")
	if len(h) > len("Bearer ") && strings.EqualFold(h[:len("Bearer ")], "Bearer ") {
		return strings.TrimSpace(h[len("Bearer "):])
	}
	return ""
}

// writeProblem writes an RFC 9457 problem+json error document.
func writeProblem(w http.ResponseWriter, status int, title, detail string) {
	title = localizedProblemTitle(status, title)
	if status >= 500 {
		detail = serverFaultDetail(w, status, title, detail)
	}
	w.Header().Set("Content-Type", "application/problem+json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(problemBody(w, status, title, detail))
}

// commonProblemStatuses are the status codes whose titles are translated for
// non-English catalogs. The English output keeps every handler-supplied title
// verbatim, so existing API text is unchanged.
var commonProblemStatuses = map[int]bool{
	http.StatusBadRequest:          true,
	http.StatusUnauthorized:        true,
	http.StatusForbidden:           true,
	http.StatusNotFound:            true,
	http.StatusConflict:            true,
	http.StatusUnprocessableEntity: true,
	http.StatusInternalServerError: true,
	http.StatusServiceUnavailable:  true,
}

func localizedProblemTitle(status int, title string) string {
	if uiLang == i18n.DefaultLang || !commonProblemStatuses[status] {
		return title
	}
	key := "http.title." + strconv.Itoa(status)
	if translated := i18n.T(uiLang, key); translated != key {
		return translated
	}
	return title
}

// serverFaultDetail keeps stderr, paths and SQL out of 5xx responses; the raw
// text stays in the local log under the request id returned as problem.instance.
func serverFaultDetail(w http.ResponseWriter, status int, title, detail string) string {
	log.Printf("api fault status=%d title=%q requestId=%s detail=%q", status, title, w.Header().Get("X-Request-Id"), detail)
	return "the request could not be completed"
}

// untrustedDetail keeps command stderr, paths and SQL out of 4xx responses from
// operations that shell out or touch the store.
func untrustedDetail(w http.ResponseWriter, err error) string {
	log.Printf("api failure requestId=%s detail=%q", w.Header().Get("X-Request-Id"), err.Error())
	return "the operation failed"
}

// writeProblemDetail is writeProblem with the standard status title.
func writeProblemDetail(w http.ResponseWriter, status int, detail string) {
	writeProblem(w, status, http.StatusText(status), detail)
}

// writeProblemCode is writeProblem with a machine-readable code field.
func writeProblemCode(w http.ResponseWriter, status int, code, detail string) {
	title := localizedProblemTitle(status, http.StatusText(status))
	if status >= 500 {
		detail = serverFaultDetail(w, status, title, detail)
	}
	body := problemBody(w, status, title, detail)
	body["code"] = code
	w.Header().Set("Content-Type", "application/problem+json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

func problemBody(w http.ResponseWriter, status int, title, detail string) map[string]any {
	return map[string]any{
		"type":     "about:blank",
		"title":    title,
		"status":   status,
		"detail":   detail,
		"instance": w.Header().Get("X-Request-Id"),
	}
}

func newRequestID() string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// Serve starts a loopback HTTP API. Build-capable prompts require a bearer
// token (CREATECODE_TOKEN); without it only read-only (plan) prompts run.
// serveUsageOutput is where --help writes; tests replace it.
var serveUsageOutput io.Writer = os.Stdout

const serveUsage = `Usage: createcode serve [flags]

Start the local CreateCode HTTP API (default 127.0.0.1:8090).

Flags:
  --addr <host:port>           listen address (default 127.0.0.1:8090)
  --pipe <path>                serve on a Windows named pipe instead of TCP
  --web                        also serve the web UI on --addr (loopback only)
  --web-root <dir>             serve the web UI from this directory
  --tailscale                  add a tailnet HTTPS listener (implies --web)
  --tailscale-hostname <name>  tailnet host name (default createcode)
  --tailscale-allow <list>     tailnet identities allowed to sign in
  --tailscale-dir <dir>        tailnet state directory
  --watch <dir>                watch a folder for triggers (repeatable)
  --max <n>                    maximum concurrent runs
  --lang <en|ja>               language for server messages
  -h, --help                   show this help
`

func Serve(args []string) error {
	addr := "127.0.0.1:8090"
	pipePath := ""
	max := 0
	webEnabled := false
	webRootFlag := ""
	tailOpts := tailscaleOptions{hostname: "createcode"}
	var watchDirs []string
	for i := 0; i < len(args); i++ {
		switch {
		case args[i] == "--web":
			webEnabled = true
		case args[i] == "--web-root":
			if i+1 >= len(args) {
				return errors.New("--web-root requires a directory")
			}
			i++
			webRootFlag = args[i]
		case strings.HasPrefix(args[i], "--web-root="):
			webRootFlag = strings.TrimPrefix(args[i], "--web-root=")
		case args[i] == "--tailscale":
			tailOpts.enabled = true
		case args[i] == "--tailscale-hostname":
			if i+1 >= len(args) {
				return errors.New("--tailscale-hostname requires a value")
			}
			i++
			tailOpts.hostname = args[i]
		case strings.HasPrefix(args[i], "--tailscale-hostname="):
			tailOpts.hostname = strings.TrimPrefix(args[i], "--tailscale-hostname=")
		case args[i] == "--tailscale-allow":
			if i+1 >= len(args) {
				return errors.New("--tailscale-allow requires a comma-separated login list")
			}
			i++
			tailOpts.allow = args[i]
		case strings.HasPrefix(args[i], "--tailscale-allow="):
			tailOpts.allow = strings.TrimPrefix(args[i], "--tailscale-allow=")
		case args[i] == "--tailscale-dir":
			if i+1 >= len(args) {
				return errors.New("--tailscale-dir requires a directory")
			}
			i++
			tailOpts.dir = args[i]
		case strings.HasPrefix(args[i], "--tailscale-dir="):
			tailOpts.dir = strings.TrimPrefix(args[i], "--tailscale-dir=")
		case args[i] == "--addr":
			if i+1 < len(args) {
				i++
				addr = args[i]
			}
		case strings.HasPrefix(args[i], "--addr="):
			addr = strings.TrimPrefix(args[i], "--addr=")
		case args[i] == "--pipe":
			if i+1 >= len(args) {
				return errors.New("--pipe requires a Windows named pipe path")
			}
			i++
			pipePath = args[i]
		case strings.HasPrefix(args[i], "--pipe="):
			pipePath = strings.TrimPrefix(args[i], "--pipe=")
		case args[i] == "--lang":
			if i+1 >= len(args) {
				return errors.New(i18n.T(uiLang, "cli.flag_requires_value", "flag", "--lang"))
			}
			i++
			uiLang = i18n.Resolve(args[i])
		case strings.HasPrefix(args[i], "--lang="):
			uiLang = i18n.Resolve(strings.TrimPrefix(args[i], "--lang="))
		case args[i] == "--watch":
			if i+1 >= len(args) {
				return fmt.Errorf("--watch requires a directory")
			}
			i++
			watchDirs = append(watchDirs, args[i])
		case strings.HasPrefix(args[i], "--watch="):
			watchDirs = append(watchDirs, strings.TrimPrefix(args[i], "--watch="))
		case args[i] == "--max":
			if i+1 >= len(args) {
				return fmt.Errorf("--max requires a value")
			}
			i++
			n, err := strconv.Atoi(args[i])
			if err != nil || n <= 0 {
				return fmt.Errorf("--max requires a positive integer")
			}
			max = n
		case strings.HasPrefix(args[i], "--max="):
			n, err := strconv.Atoi(strings.TrimPrefix(args[i], "--max="))
			if err != nil || n <= 0 {
				return fmt.Errorf("--max requires a positive integer")
			}
			max = n
		case args[i] == "-h" || args[i] == "-help" || args[i] == "--help":
			fmt.Fprint(serveUsageOutput, serveUsage)
			return nil
		case strings.HasPrefix(args[i], "-"):
			// Never start a server on a flag it does not understand: a typo or
			// an unsupported option would otherwise open the real database.
			return fmt.Errorf("unknown serve flag %q (run `createcode serve --help`)", args[i])
		}
	}
	if tailOpts.enabled {
		webEnabled = true
		if err := validateTailnetHostname(tailOpts.hostname); err != nil {
			return err
		}
		if tailOpts.dir == "" {
			tailOpts.dir = defaultTailscaleDir()
			if tailOpts.dir == "" {
				return errors.New("--tailscale-dir is required: no user config directory is available")
			}
		}
	}
	if webEnabled && pipePath != "" {
		return errors.New("--web cannot be combined with --pipe")
	}
	// The browser surface on --addr is always loopback-only plain HTTP; remote
	// browsers reach the server through the separate tailnet HTTPS listener.
	if webEnabled && !localauth.IsLoopbackAddr(addr) {
		return fmt.Errorf("--web and --tailscale require a loopback --addr (got %s); remote browsers use the tailnet HTTPS listener", addr)
	}
	st, err := session.OpenDefault()
	if err != nil {
		return err
	}
	defer st.Close()
	ledger, err := run.New(st.DB())
	if err != nil {
		return err
	}
	token := os.Getenv("CREATECODE_SERVE_TOKEN")
	if token == "" {
		token = os.Getenv("CREATECODE_TOKEN")
	}
	if token == "" && pipePath == "" {
		if !localauth.IsLoopbackAddr(addr) {
			return fmt.Errorf("no API token configured for non-loopback %s: set CREATECODE_SERVE_TOKEN (or CREATECODE_TOKEN)", addr)
		}
		stored, tokenPath, err := localauth.LoadOrCreate()
		if err != nil {
			return err
		}
		token = stored
		log.Printf("local API token ready at %s", tokenPath)
	}
	if pipePath != "" {
		if token != "" {
			return errors.New("--pipe cannot be combined with a bearer token")
		}
		if err := validateCreateCodePipePath(pipePath); err != nil {
			return err
		}
	} else {
		if err := st.SeedAPIToken(context.Background(), "admin", "read write approve admin", hashToken(token)); err != nil {
			return err
		}
	}
	if max == 0 {
		max = config.Resolve().MaxConcurrency
	}
	s := newServer(st, token, ledger, max, serveWaitDefault)
	s.localIPC = pipePath != ""
	defer s.cancelBackground()
	defer s.terminals.Close()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if webEnabled {
		webRoot, rootErr := webui.Resolve(webRootFlag)
		if rootErr != nil {
			return rootErr
		}
		static, staticErr := webui.Handler(webRoot, false)
		if staticErr != nil {
			return staticErr
		}
		if closer, ok := static.(interface{ Close() error }); ok {
			defer closer.Close()
		}
		s.web = &webConfig{
			static:     static,
			baseURL:    loopbackWebBaseURL(addr),
			middleware: []func(http.Handler) http.Handler{hostAllowlist(loopbackWebHosts(addr))},
		}
	}

	// The tailnet listener shares the web surface but authenticates with WhoIs.
	var tailnetNode *tailnet.Node
	var tailnetAllow map[string]bool
	var tailnetWhoIsImpl tailnetWhoIs
	var tailnetDomains []string
	if tailOpts.enabled {
		node, startErr := tailnet.Start(ctx, tailnet.Config{Hostname: tailOpts.hostname, Dir: tailOpts.dir, Logf: tailnetUserLogf})
		if startErr != nil {
			return startErr
		}
		tailnetNode = node
		defer tailnetNode.Close()
		domains, domainsErr := node.CertDomains(ctx)
		if domainsErr != nil {
			return domainsErr
		}
		if len(domains) == 0 {
			return errors.New("--tailscale: the tailnet returned no certificate domain")
		}
		selfLogin, tagged, loginErr := node.SelfLogin(ctx)
		if loginErr != nil {
			return loginErr
		}
		allow, allowErr := resolveTailnetAllow(tailOpts.allow, selfLogin, tagged)
		if allowErr != nil {
			return allowErr
		}
		tailnetAllow = allow
		tailnetWhoIsImpl = tsnetWhoIs{node: node}
		tailnetDomains = domains
		s.web.baseURL = "https://" + strings.TrimSuffix(domains[0], ".")
		fmt.Fprintln(os.Stderr, certificateTransparencyNotice)
	}

	if webEnabled {
		pairToken, expires, pairErr := s.pairings.Issue()
		if pairErr != nil {
			return pairErr
		}
		// The pairing URL and QR are printed with fmt (never the log package)
		// and only when the operator can actually see the terminal.
		if term.IsTerminal(int(os.Stdout.Fd())) {
			printPairing(os.Stdout, s.web.baseURL+"/?pair="+pairToken, expires)
		}
	}
	previousLogWriter := log.Writer()
	log.SetOutput(diagnosticLogOutput(os.Stderr, s.diag))
	defer log.SetOutput(previousLogWriter)
	if v := os.Getenv("CREATECODE_RATE_LIMIT"); v != "" {
		n, rerr := strconv.Atoi(v)
		if rerr != nil || n < 0 {
			return fmt.Errorf("CREATECODE_RATE_LIMIT must be a non-negative integer (requests per minute)")
		}
		if n == 0 {
			s.rate = nil
		} else {
			s.rate = newRateLimiter(n, time.Minute)
		}
	}

	// A crashed process leaves a lease that is still valid, so expire leases of
	// dead local processes before classifying runs and jobs.
	if n, err := ledger.ExpireDeadLeases(ctx); err != nil {
		log.Printf("warning: dead lease sweep: %v", err)
	} else if n > 0 {
		log.Printf("expired %d dead lease(s)", n)
	}
	if res, err := ledger.PrepareRecovery(ctx, time.Now().UnixMilli()); err != nil {
		log.Printf("warning: stale run recovery: %v", err)
	} else if res.Runs+res.Intents+res.Jobs > 0 {
		log.Printf("marked interrupted: %d run(s), %d intent(s), %d job(s)",
			res.Runs, res.Intents, res.Jobs)
	}
	// No tool call can still be waiting after a restart, so any persisted
	// pending question is expired instead of accepting an answer that would hang.
	if n, err := st.ExpireAllPending(ctx); err != nil {
		log.Printf("warning: pending question sweep: %v", err)
	} else if n > 0 {
		log.Printf("expired %d pending question(s)", n)
	}
	if n, err := s.runQueuedJobs(s.askContext(ctx), st, ledger); err != nil {
		log.Printf("warning: queue recovery: %v", err)
	} else if n > 0 {
		log.Printf("recovered %d queued job(s)", n)
	}

	apiHandler := s.handler()
	handler := apiHandler
	if s.web != nil {
		handler = s.webHandlerFor(apiHandler)
	}
	srv := &http.Server{Addr: addr, Handler: handler, ConnContext: listenerKindConnContext(listenerLoopback)}
	var tailnetServer *http.Server
	if tailnetNode != nil {
		tailnetServer = &http.Server{
			Handler:     s.tailnetListenerHandler(apiHandler, tailnetAllow, tailnetWhoIsImpl, tailnetDomains),
			ConnContext: listenerKindConnContext(listenerTailnet),
		}
	}
	shutdownTargets := shutdownGroup{srv}
	if tailnetServer != nil {
		shutdownTargets = append(shutdownTargets, tailnetServer)
	}
	shutdownDone := make(chan error, 1)
	// Run due scheduled prompts on a timer, then drain any queued jobs
	// (including those enqueued by file triggers).
	s.backgroundWorkers.Add(1)
	go func() {
		defer s.backgroundWorkers.Done()
		ticker := time.NewTicker(30 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				_, _ = RunDueSchedules(s.askContext(ctx))
				_, _ = s.runQueuedJobs(s.askContext(ctx), st, ledger)
			}
		}
	}()
	// Restore persisted file triggers for known workspaces and start any explicit
	// --watch roots. API changes replace the corresponding watcher at runtime.
	s.restoreTriggerWatchers(ctx, watchDirs)
	go func() {
		<-ctx.Done()
		shutdownDone <- s.shutdown(context.Background(), shutdownTargets, serveShutdownTimeout(), os.Stderr)
	}()
	var listener net.Listener
	if pipePath != "" {
		listener, err = listenCreateCodePipe(pipePath)
		if err != nil {
			stop()
			shutdownErr := <-shutdownDone
			return errors.Join(err, shutdownErr)
		}
		log.Printf("listening on Windows named pipe %s", pipePath)
	} else {
		listener, err = net.Listen("tcp", addr)
		if err != nil {
			stop()
			shutdownErr := <-shutdownDone
			return errors.Join(err, shutdownErr)
		}
		log.Printf("listening on http://%s", addr)
	}
	var tailnetListener net.Listener
	if tailnetServer != nil {
		tailnetListener, err = tailnetNode.ListenTLS()
		if err != nil {
			stop()
			shutdownErr := <-shutdownDone
			return errors.Join(err, shutdownErr)
		}
		log.Printf("listening on tailnet HTTPS as %s", s.web.baseURL)
	}

	// Both servers run until shutdown; either failing stops the pair.
	serveErrs := make(chan error, 2)
	go func() { serveErrs <- srv.Serve(listener) }()
	serverCount := 1
	if tailnetServer != nil {
		serverCount++
		go func() { serveErrs <- tailnetServer.Serve(tailnetListener) }()
	}
	var serveErr error
	for i := 0; i < serverCount; i++ {
		result := <-serveErrs
		if result != nil && !errors.Is(result, http.ErrServerClosed) && serveErr == nil {
			serveErr = result
			stop()
		}
	}
	if serveErr != nil {
		shutdownErr := <-shutdownDone
		return errors.Join(serveErr, shutdownErr)
	}
	// Let the signal path finish logging (including the forced-close line)
	// before the process exits.
	if err := <-shutdownDone; err != nil {
		return err
	}
	return nil
}

func (s *server) handlePrompt(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, errMap(fmt.Errorf("use POST")))
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 56<<20)
	var body struct {
		SessionID       string              `json:"sessionID"`
		Cwd             string              `json:"cwd"`
		Prompt          string              `json:"prompt"`
		Images          []string            `json:"images"`
		InlineImages    []inlinePromptImage `json:"inlineImages"`
		DisplayPreviews []inlinePromptImage `json:"displayPreviews"`
		Command         string              `json:"command"`
		Arguments       string              `json:"arguments"`
		Mode            string              `json:"mode"`
		Effort          string              `json:"effort"`
		AgentName       string              `json:"agentName"`
		Goal            string              `json:"goal"`
		Done            string              `json:"done"`
		Audit           string              `json:"audit"`
		AuditCmd        json.RawMessage     `json:"auditCmd"`
		AuditCmdAlt     json.RawMessage     `json:"audit_cmd"`
		MaxTurns        int                 `json:"maxTurns"`
		TimeoutSeconds  int                 `json:"timeoutSeconds"`
		Async           bool                `json:"async"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, errMap(fmt.Errorf("invalid JSON body")))
		return
	}
	if strings.TrimSpace(body.Prompt) == "" && strings.TrimSpace(body.Command) == "" && len(body.Images) == 0 && len(body.InlineImages) == 0 {
		writeJSON(w, http.StatusBadRequest, errMap(fmt.Errorf("prompt is required")))
		return
	}
	modeCwd := strings.TrimSpace(body.Cwd)
	if modeCwd == "" && strings.TrimSpace(body.SessionID) != "" && s.st != nil {
		if sess, err := s.st.GetSession(r.Context(), body.SessionID); err == nil && sess != nil {
			modeCwd = sess.CWD
		}
	}
	mode, merr := agent.NormalizeMode(defaultRunMode(modeCwd, body.Mode))
	if merr != nil {
		writeJSON(w, http.StatusBadRequest, errMap(merr))
		return
	}
	effort := strings.ToLower(strings.TrimSpace(body.Effort))
	if effort != "" && effort != "low" && effort != "medium" && effort != "high" {
		writeProblem(w, http.StatusBadRequest, "invalid effort", "effort must be empty, low, medium, or high")
		return
	}
	if body.MaxTurns < 0 || body.MaxTurns > 100 {
		writeProblem(w, http.StatusBadRequest, "invalid maxTurns", "maxTurns must be zero or between 1 and 100")
		return
	}
	if body.TimeoutSeconds < 0 || body.TimeoutSeconds > maxRunTimeoutSeconds {
		writeProblem(w, http.StatusBadRequest, "invalid timeoutSeconds", "timeoutSeconds must be zero or between 1 and 86400")
		return
	}
	runTimeout := s.effectiveRunTimeout(body.TimeoutSeconds)
	runTimeoutMS := int64(runTimeout / time.Millisecond)
	auditCmds, aerr := auditCommandsFromJSON(body.AuditCmd)
	if aerr != nil {
		writeProblem(w, http.StatusBadRequest, "invalid audit command", aerr.Error())
		return
	}
	altCmds, aerr := auditCommandsFromJSON(body.AuditCmdAlt)
	if aerr != nil {
		writeProblem(w, http.StatusBadRequest, "invalid audit command", aerr.Error())
		return
	}
	auditCmds = append(auditCmds, altCmds...)
	plan := promptPlan{
		Goal:      strings.TrimSpace(body.Goal),
		Done:      strings.TrimSpace(body.Done),
		Audit:     strings.TrimSpace(body.Audit),
		AuditCmds: auditCmds,
		MaxTurns:  body.MaxTurns,
	}
	if plan.MaxTurns == 0 {
		plan.MaxTurns = 1
	}
	// App convention: a mutating POST must carry an Idempotency-Key so retries
	// are safe.
	if strings.TrimSpace(r.Header.Get("Idempotency-Key")) == "" {
		writeProblem(w, http.StatusBadRequest, "idempotency key required", "POST /api/v1/prompt requires an Idempotency-Key header")
		return
	}
	if mode == agent.ModeBuild {
		if !s.localIPC && (s.token == "" || r.Header.Get("Authorization") != "Bearer "+s.token) {
			writeJSON(w, http.StatusForbidden, errMap(fmt.Errorf("build mode requires Authorization: Bearer $CREATECODE_TOKEN")))
			return
		}
	}
	if body.SessionID != "" {
		if sess, err := s.st.GetSession(r.Context(), body.SessionID); err == nil {
			isTemporary, err := s.st.IsTemporarySession(r.Context(), body.SessionID)
			if err != nil {
				writeProblem(w, http.StatusInternalServerError, "workspace unavailable", "temporary workspace ownership could not be checked")
				return
			}
			if isTemporary {
				if body.Cwd == "" {
					body.Cwd = sess.CWD
				}
				root, err := s.st.IsTemporaryWorkspaceRoot(r.Context(), body.SessionID, body.Cwd)
				if err != nil {
					writeProblem(w, http.StatusInternalServerError, "workspace unavailable", "temporary workspace ownership could not be checked")
					return
				}
				if !root {
					writeProblem(w, http.StatusConflict, "workspace session mismatch", "a temporary session cannot run outside its assigned workspace")
					return
				}
			}
		}
	}
	if body.Cwd != "" {
		owner, temporary, err := s.st.TemporaryWorkspaceOwner(r.Context(), body.Cwd)
		if err != nil {
			writeProblem(w, http.StatusInternalServerError, "workspace unavailable", "temporary workspace ownership could not be checked")
			return
		}
		if temporary && owner != body.SessionID {
			writeProblem(w, http.StatusConflict, "workspace session mismatch", "a temporary workspace can only be used by its owning session")
			return
		}
	}
	if !s.requireWorkspaceSession(w, r, body.Cwd, body.SessionID) {
		return
	}
	if _, gateErr := s.checkBuildPlanGate(r, body.SessionID, mode); gateErr != nil {
		writeProblem(w, http.StatusConflict, "plan approval required", gateErr.Error())
		return
	}
	root := strings.TrimSpace(body.Cwd)
	if root == "" {
		root = workspaceRoot(r)
	}
	if plan.Done != "" {
		ws, err := tool.NewWorkspace(root)
		if err != nil {
			writeProblem(w, http.StatusBadRequest, "invalid workspace", err.Error())
			return
		}
		if err := ws.CheckCommand(plan.Done); err != nil {
			writeProblem(w, http.StatusBadRequest, "invalid completion command", err.Error())
			return
		}
	}
	if len(body.Images)+len(body.InlineImages) > maxPromptImages {
		writeProblem(w, http.StatusBadRequest, "image attachment rejected", fmt.Sprintf("at most %d images can be attached to one message", maxPromptImages))
		return
	}
	images, imageErr := loadPromptImages(root, body.Images)
	if imageErr != nil {
		writeProblem(w, http.StatusBadRequest, "image attachment rejected", imageErr.Error())
		return
	}
	inlineImages, imageErr := loadInlinePromptImages(body.InlineImages)
	if imageErr != nil {
		writeProblem(w, http.StatusBadRequest, "image attachment rejected", imageErr.Error())
		return
	}
	displayPreviews, previewErr := loadInlineDisplayImages(body.DisplayPreviews)
	if previewErr != nil {
		writeProblem(w, http.StatusBadRequest, "display preview rejected", previewErr.Error())
		return
	}
	images = append(images, inlineImages...)
	if imageErr = validatePromptImageLimits(images); imageErr != nil {
		writeProblem(w, http.StatusBadRequest, "image attachment rejected", imageErr.Error())
		return
	}
	for _, image := range images {
		if !s.authorizeBackupRead(w, r, image.Data) {
			return
		}
	}
	imagePaths, imageErr := workspaceRelativePaths(root, body.Images)
	if imageErr != nil {
		writeProblem(w, http.StatusBadRequest, "image attachment rejected", imageErr.Error())
		return
	}
	if name := strings.TrimSpace(body.Command); name != "" {
		cmds, _ := command.Load(root)
		cmd, ok := command.Find(cmds, name)
		if !ok {
			writeProblem(w, http.StatusNotFound, "command not found", "no custom command is named "+name)
			return
		}
		ws, err := tool.NewWorkspace(root)
		if err != nil {
			writeProblem(w, http.StatusBadRequest, "invalid workspace", err.Error())
			return
		}
		allowShell := func(string) bool { return false }
		if mode == agent.ModeBuild {
			policy := approval.LoadPolicyForMode(approval.Deny{}, root, mode)
			allowShell = func(c string) bool {
				raw, _ := json.Marshal(map[string]string{"command": c})
				return policy.Decide("bash", raw) == approval.DecisionAllow
			}
		}
		expanded, err := command.Expand(cmd, body.Arguments, ws, root, allowShell)
		if err != nil {
			writeProblem(w, http.StatusBadRequest, "command expansion failed", err.Error())
			return
		}
		body.Prompt = expanded
		if body.AgentName == "" {
			body.AgentName = cmd.Agent
		}
	}
	var selectedAgent *session.AgentDef
	agentName := ""
	if name := strings.TrimSpace(body.AgentName); name != "" {
		var err error
		selectedAgent, err = s.st.GetAgent(r.Context(), name)
		if err != nil {
			if errors.Is(err, session.ErrAgentNotFound) {
				def, derr := agentdef.LoadAgent(root, name)
				if derr != nil {
					if errors.Is(derr, agentdef.ErrNotFound) {
						writeProblem(w, http.StatusNotFound, "agent not found", "the selected agent does not exist")
					} else {
						writeProblem(w, http.StatusInternalServerError, "agent unavailable", "the selected agent could not be loaded")
					}
					return
				}
				selectedAgent = &session.AgentDef{Name: def.Name, Model: def.Model, CWD: def.CWD, Mode: def.Mode, System: def.System}
			} else {
				writeProblem(w, http.StatusInternalServerError, "agent unavailable", "the selected agent could not be loaded")
				return
			}
		}
		agentName = selectedAgent.Name
	}
	// Long-running operation (Operation=run): admit a pending run and return
	// 202 + Location; the client polls GET /api/v1/runs/{id}. Admission is
	// bounded by the concurrency limit: when saturated, 503 + Retry-After.
	if body.Async || r.URL.Query().Get("async") == "1" {
		if s.ledger == nil {
			writeProblem(w, http.StatusNotImplemented, "async unavailable", "async prompts require a run ledger")
			return
		}
		select {
		case s.sem <- struct{}{}:
		case <-time.After(s.wait):
			w.Header().Set("Retry-After", "1")
			w.Header().Set("Cache-Control", "no-cache")
			writeProblem(w, http.StatusServiceUnavailable, "server busy", "concurrency limit reached")
			return
		case <-r.Context().Done():
			return
		}
		unlockWorkspace, lockErr := s.lockPromptWorkspace(r.Context(), body.SessionID, body.Cwd)
		if lockErr != nil {
			<-s.sem
			writeProblem(w, 400, "workspace unavailable", untrustedDetail(w, lockErr))
			return
		}
		releaseRun, runOK := s.lockSessionRun(body.SessionID)
		if !runOK {
			<-s.sem
			unlockWorkspace()
			writeProblem(w, http.StatusConflict, "run in progress", "another prompt is already running in this session")
			return
		}
		runID, aerr := s.ledger.AdmitRunWithAgent(r.Context(), body.SessionID, body.Prompt, mode, body.Cwd, agentName, "", "", "")
		unlockWorkspace()
		if aerr != nil {
			<-s.sem
			releaseRun()
			writeProblem(w, http.StatusInternalServerError, "admit failed", aerr.Error())
			return
		}
		if err := s.ledger.SetRunTimeout(r.Context(), runID, runTimeoutMS); err != nil {
			// Never leave an admitted run pending: it would hold the session.
			_ = s.ledger.CancelPendingAgentRun(context.WithoutCancel(r.Context()), runID, "run timeout could not be recorded")
			<-s.sem
			releaseRun()
			writeProblem(w, http.StatusInternalServerError, "admit failed", err.Error())
			return
		}
		location := "/api/v1/runs/" + runID
		w.Header().Set("Location", location)
		writeJSON(w, http.StatusAccepted, map[string]string{"runID": runID, "location": location})
		s.emitSession(body.SessionID, "prompt", map[string]string{"runID": runID, "sessionID": body.SessionID, "status": "accepted"})
		s.startAsyncRun(runID, body.SessionID, body.Cwd, body.Prompt, imagePaths, inlineImages, displayPreviews, mode, effort, plan, s.actorOf(r), false, selectedAgent, func() { <-s.sem; releaseRun() })
		return
	}
	// Admission control: bound concurrent executions process-wide; shed load
	// with 503 when the limit stays reached past the wait budget.
	select {
	case s.sem <- struct{}{}:
		defer func() { <-s.sem }()
	case <-time.After(s.wait):
		writeJSON(w, http.StatusServiceUnavailable, errMap(fmt.Errorf("server busy: concurrency limit %d reached", cap(s.sem))))
		return
	case <-r.Context().Done():
		return
	}
	jobID := ""
	unlockWorkspace, lockErr := s.lockPromptWorkspace(r.Context(), body.SessionID, body.Cwd)
	if lockErr != nil {
		writeProblem(w, 400, "workspace unavailable", untrustedDetail(w, lockErr))
		return
	}
	releaseRun, runOK := s.lockSessionRun(body.SessionID)
	if !runOK {
		unlockWorkspace()
		writeProblem(w, http.StatusConflict, "run in progress", "another prompt is already running in this session")
		return
	}
	defer releaseRun()
	if s.ledger != nil {
		id, err := s.ledger.EnqueueJob(r.Context(), body.SessionID, body.Prompt, mode, body.Cwd)
		if err != nil {
			unlockWorkspace()
			writeProblem(w, 500, "admit failed", err.Error())
			return
		}
		jobID = id
		claimed, claimErr := s.ledger.ClaimJobByID(r.Context(), jobID)
		if claimErr != nil {
			unlockWorkspace()
			writeProblem(w, http.StatusInternalServerError, "admit failed", claimErr.Error())
			return
		}
		if claimed == nil {
			unlockWorkspace()
			writeProblem(w, http.StatusConflict, "run already claimed", "another worker is already running this prompt")
			return
		}
		if err := s.ledger.SetRunTimeout(r.Context(), jobID, runTimeoutMS); err != nil {
			// The job is already claimed; finish it so it does not stay running.
			_ = s.ledger.FinishJob(context.WithoutCancel(r.Context()), jobID, run.JobFailed, "run timeout could not be recorded")
			unlockWorkspace()
			writeProblem(w, http.StatusInternalServerError, "admit failed", err.Error())
			return
		}
		unlockWorkspace()
	} else {
		defer unlockWorkspace()
	}
	ctx := withPromptDisplayImages(withPromptInlineImages(withPromptImages(withPromptPlan(withPromptEffort(run.ContextWithActor(r.Context(), s.actorOf(r)), effort), plan), imagePaths), inlineImages), displayPreviews)
	if jobID != "" {
		var cancel context.CancelFunc
		ctx, cancel = context.WithCancel(core.ContextWithStopRunID(ctx, jobID))
		defer cancel()
		if runTimeout > 0 {
			var timeoutCancel context.CancelFunc
			ctx, timeoutCancel = context.WithTimeoutCause(ctx, runTimeout, errWallClockTimeout)
			defer timeoutCancel()
		}
		s.live.Add(jobID, body.SessionID, cancel)
		defer s.live.Remove(jobID)
	}
	sessionID, reply, err := s.execute(withSelectedAgent(ctx, selectedAgent), body.SessionID, body.Cwd, body.Prompt, mode)
	if jobID != "" {
		status, msg := jobStatusFor(err)
		if err != nil && wallClockTimedOut(ctx) {
			status, msg = run.JobFailed, wallClockErrorText(runTimeout)
			_ = s.ledger.SetRunProgress(context.WithoutCancel(ctx), jobID, 0, "wall-clock")
		}
		_ = s.ledger.FinishJob(context.WithoutCancel(r.Context()), jobID, status, msg)
	}
	if err != nil {
		writeJSON(w, httpStatus(err), errMap(err))
		return
	}
	out := map[string]string{"sessionID": sessionID, "reply": reply}
	if jobID != "" {
		out["jobID"] = jobID
	}
	writeJSON(w, http.StatusOK, out)
	s.emitSession(sessionID, "prompt", map[string]string{"jobID": jobID, "sessionID": sessionID, "status": "done"})
	s.drainQueued()
}

// runAsync executes an admitted run in the background (the concurrency slot is
// released by the caller) and records its response or error. The executor
// adopts the run id stamped on the context.
func (s *server) startAsyncRun(runID, sessionID, cwd, prompt string, imagePaths []string, inlineImages, displayPreviews []attach.Image, mode, effort string, plan promptPlan, actor string, persistedPrompt bool, selectedAgent *session.AgentDef, release func()) {
	ctx := s.backgroundCtx
	if ctx == nil {
		ctx = context.Background()
	}
	ctx = withPromptPlan(withPromptEffort(core.ContextWithRunID(ctx, runID), effort), plan)
	ctx = withPromptDisplayImages(ctx, displayPreviews)
	var timeout time.Duration
	if s.ledger != nil {
		if rn, err := s.ledger.GetRun(ctx, runID); err == nil && rn != nil && rn.TimeoutMS > 0 {
			timeout = time.Duration(rn.TimeoutMS) * time.Millisecond
		}
	}
	ctx = withRunTimeout(ctx, timeout)
	runCtx, cancel := context.WithCancel(ctx)
	timeoutCancel := func() {}
	if timeout > 0 {
		runCtx, timeoutCancel = context.WithTimeoutCause(runCtx, timeout, errWallClockTimeout)
	}
	s.live.Add(runID, sessionID, cancel)
	s.asyncRuns.Add(1)
	go func() {
		defer s.asyncRuns.Done()
		defer release()
		defer s.live.Remove(runID)
		defer timeoutCancel()
		defer cancel()
		s.runAsync(runCtx, runID, sessionID, cwd, prompt, imagePaths, inlineImages, mode, effort, plan, actor, persistedPrompt, selectedAgent)
	}()
}

// pollStop turns a durable stop request into cancellation, so a stop issued in
// one process reaches a run executed by another.
func pollStop(ctx context.Context, cancel context.CancelFunc, ledger *run.Store, runID string) {
	t := time.NewTicker(500 * time.Millisecond)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			if ok, err := ledger.StopRequested(context.Background(), runID); err == nil && ok {
				cancel()
				return
			}
		}
	}
}

// drainQueued starts a background drain so queued prompts run as soon as their
// session is free instead of waiting for the 30s timer.
func (s *server) drainQueued() {
	if s.ledger == nil {
		return
	}
	ctx := s.backgroundCtx
	if ctx == nil {
		ctx = context.Background()
	}
	if ctx.Err() != nil {
		return
	}
	s.queueDrains.Add(1)
	go func() {
		defer s.queueDrains.Done()
		_, _ = s.runQueuedJobs(s.askContext(ctx), s.st, s.ledger)
	}()
}

func (s *server) waitAsyncRuns(ctx context.Context) error {
	done := make(chan struct{})
	go func() {
		s.asyncRuns.Wait()
		s.queueDrains.Wait()
		close(done)
	}()
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (s *server) runAsync(ctx context.Context, runID, sessionID, cwd, prompt string, imagePaths []string, inlineImages []attach.Image, mode, effort string, plan promptPlan, actor string, persistedPrompt bool, selectedAgent *session.AgentDef) {
	defer s.drainQueued()
	if persistedPrompt {
		ctx = context.WithValue(ctx, persistedPromptKey{}, true)
	}
	if actor != "" {
		ctx = run.ContextWithActor(ctx, actor)
	}
	ctx = withSelectedAgent(ctx, selectedAgent)
	ctx = withPromptInlineImages(withPromptImages(ctx, imagePaths), inlineImages)
	testRunner := s.runFn != nil
	var testLeaseID string
	if testRunner {
		adoptCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		leaseID, err := s.ledger.Adopt(adoptCtx, runID)
		cancel()
		if err != nil {
			return
		}
		testLeaseID = leaseID
	}
	_, reply, err := s.execute(ctx, sessionID, cwd, prompt, mode)
	if testRunner {
		if err != nil {
			_ = s.ledger.SetRunErrorOwned(ctx, runID, testLeaseID, err.Error())
		} else {
			_ = s.ledger.SetRunResponseOwned(ctx, runID, testLeaseID, reply)
		}
		status := run.StatusCompleted
		if err != nil {
			status = run.StatusFailed
			if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
				status = run.StatusCancelled
			}
		}
		_ = s.ledger.FinishOwned(context.WithoutCancel(ctx), runID, testLeaseID, status)
	}
	wall := wallClockTimedOut(ctx)
	if wall && err != nil {
		s.finalizeWallClock(ctx, runID, runTimeoutFromContext(ctx))
	}
	if err != nil {
		if s.st != nil {
			persistCtx := context.WithoutCancel(ctx)
			errText := err.Error()
			if wall {
				errText = wallClockErrorText(runTimeoutFromContext(ctx))
			}
			notice := session.Notification{
				Session: sessionID, Type: "error", Payload: errText,
				Category: session.NotificationCategoryRunFailure,
				Severity: session.NotificationSeverityError,
			}
			if !wall && (errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded)) {
				notice.Category = session.NotificationCategoryRunCancel
				notice.Severity = session.NotificationSeverityInfo
			} else if runID != "" {
				notice.IncidentID = "run:" + runID
				notice.OpenedAt = time.Now().UnixMilli()
				notice.CreatedAt = notice.OpenedAt
			}
			if noticeID, noticeErr := s.st.AddNotificationRecord(persistCtx, notice); noticeErr == nil {
				status := "failed"
				if notice.Category == session.NotificationCategoryRunCancel {
					status = "cancelled"
				}
				s.emitSession(sessionID, "notice", map[string]any{"id": noticeID, "runID": runID, "status": status})
			}
			_, _ = s.st.AddError(persistCtx, sessionID, runID, errText)
		}
		return
	}
	if s.st != nil {
		if noticeID, err := s.st.AddNotificationRecord(context.WithoutCancel(ctx), session.Notification{
			Session: sessionID, Type: "completed", Payload: "Task completed",
			Category: session.NotificationCategoryRunComplete, Severity: session.NotificationSeverityInfo,
		}); err == nil {
			s.emitSession(sessionID, "notice", map[string]any{"id": noticeID, "runID": runID, "status": "completed"})
		}
	}
}

// approvalBackend is a session-backed ApprovalBackend for the serve path.
type approvalBackend struct {
	st        *session.Store
	runID     string
	session   string
	onPending func(session.Approval)
}

func (b approvalBackend) Request(ctx context.Context, tool, args string) (string, error) {
	return b.RequestWithReason(ctx, tool, args, "")
}

func (b approvalBackend) RequestWithReason(ctx context.Context, tool, args, reasonCode string) (string, error) {
	id := "ap_" + newRequestID()
	expires := time.Now().Add(agentrun.ApprovalTimeout()).UnixMilli()
	approvalRecord := session.Approval{
		ID: id, RunID: b.runID, Session: b.session, Tool: tool, Args: args, ReasonCode: reasonCode, ExpiresAt: expires,
	}
	// A tool the user allowed for this session is recorded as an approval so the
	// decision stays auditable, but it never blocks the run.
	if toolAllowedForSession(b.st, b.session, tool) {
		approvalRecord.Status = session.ApprovalApproved
		approvalRecord.DecidedBy = "session"
		approvalRecord.DecidedAt = time.Now().UnixMilli()
	}
	err := b.st.CreateApproval(ctx, approvalRecord)
	if err == nil && b.onPending != nil && approvalRecord.Status == "" {
		b.onPending(approvalRecord)
	}
	return id, err
}

func (b approvalBackend) Status(ctx context.Context, id string) (string, error) {
	ap, err := b.st.GetApproval(ctx, id)
	if err != nil || ap == nil {
		return "", err
	}
	if ap.Status == session.ApprovalPending && ap.ExpiresAt > 0 && ap.ExpiresAt < time.Now().UnixMilli() {
		return session.ApprovalExpired, nil
	}
	return ap.Status, nil
}

// deriveTitleFromPrompt uses the first non-empty line of the initial prompt as
// a deterministic session title, capped at 60 runes. It never invents words.
func deriveTitleFromPrompt(prompt string) string {
	for _, line := range strings.Split(prompt, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		runes := []rune(line)
		if len(runes) > 60 {
			return string(runes[:60]) + "…"
		}
		return line
	}
	return ""
}

// autoTitleSession names a session from its first prompt only while the title
// is still empty, so a user-chosen title is never overwritten.
func (s *server) autoTitleSession(ctx context.Context, sessionID, prompt string) {
	if s.st == nil || sessionID == "" {
		return
	}
	sess, err := s.st.GetSession(ctx, sessionID)
	if err != nil || sess == nil || strings.TrimSpace(sess.Title) != "" {
		return
	}
	title := deriveTitleFromPrompt(prompt)
	if title == "" {
		return
	}
	_ = s.st.UpdateSessionMeta(ctx, sessionID, &title, nil, nil, nil)
}

func (s *server) execute(ctx context.Context, sessionID, cwd, prompt, mode string) (string, string, error) {
	if s.keepAwake != nil && config.KeepAwake(cwd) {
		release := s.keepAwake.Acquire()
		defer release()
	}
	s.autoTitleSession(ctx, sessionID, prompt)
	ctx = tool.WithAsk(ctx, tool.AskOptions{
		Asker:   s.asks,
		Session: sessionID,
		Timeout: askTimeout(),
	})
	ctx = withApprovalPushNotifier(ctx, s.notifyPendingApproval)
	var outSession, reply string
	var err error
	if s.runFn != nil {
		outSession, reply, err = s.runFn(ctx, s.live, s.agents, sessionID, cwd, prompt, mode)
	} else {
		outSession, reply, err = runPromptCore(ctx, s.st, s.live, s.agents, s.ledger, sessionID, cwd, prompt, mode)
	}
	s.runCompletionHook(ctx, outSession, cwd, err)
	return outSession, reply, err
}

// runCompletionHook fires the on_complete hook after a run ends. It is
// best-effort: hook failures never change the run's result.
func (s *server) runCompletionHook(ctx context.Context, sessionID, cwd string, runErr error) {
	root := strings.TrimSpace(cwd)
	if root == "" {
		root, _ = os.Getwd()
	}
	runID := core.RunIDFromContext(ctx)
	if runID == "" {
		runID = core.StopRunIDFromContext(ctx)
	}
	hooks.Load(root).OnComplete(context.WithoutCancel(ctx), runID, sessionID, completionStatus(ctx, runErr))
}

// completionStatus maps a run error to the on_complete status value. A
// wall-clock timeout is a failure, not an intentional cancellation.
func completionStatus(ctx context.Context, err error) string {
	if err == nil {
		return "completed"
	}
	if wallClockTimedOut(ctx) {
		return "failed"
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return "cancelled"
	}
	return "failed"
}

// handleSessionItem is GET/PATCH for one session. PATCH requires a strong
// If-Match (428 when missing, 412 on mismatch) and returns the new ETag.
func (s *server) handleSessionItem(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	switch r.Method {
	case http.MethodGet:
		sess, err := s.st.GetSession(r.Context(), id)
		if err != nil {
			writeProblem(w, http.StatusNotFound, "not found", "no session "+id)
			return
		}
		w.Header().Set("ETag", `"`+sessionETag(sess)+`"`)
		writeJSON(w, http.StatusOK, sess)
	case http.MethodPatch:
		sess, err := s.st.GetSession(r.Context(), id)
		if err != nil {
			writeProblem(w, http.StatusNotFound, "not found", "no session "+id)
			return
		}
		im := strings.TrimSpace(r.Header.Get("If-Match"))
		if im == "" {
			writeProblem(w, http.StatusPreconditionRequired, "precondition required", "If-Match is required for updates")
			return
		}
		if im != "*" && im != `"`+sessionETag(sess)+`"` {
			writeProblem(w, http.StatusPreconditionFailed, "precondition failed", "the If-Match validator does not match")
			return
		}
		var body struct {
			Title    *string `json:"title"`
			Model    *string `json:"model"`
			Pinned   *bool   `json:"pinned"`
			Archived *bool   `json:"archived"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			writeProblem(w, http.StatusBadRequest, "invalid body", "invalid JSON body")
			return
		}
		if err := s.st.UpdateSessionMeta(r.Context(), id, body.Title, body.Model, body.Pinned, body.Archived); err != nil {
			writeProblem(w, http.StatusInternalServerError, "update failed", err.Error())
			return
		}
		updated, err := s.st.GetSession(r.Context(), id)
		if err != nil {
			writeProblem(w, http.StatusInternalServerError, "reload failed", err.Error())
			return
		}
		w.Header().Set("ETag", `"`+sessionETag(updated)+`"`)
		writeJSON(w, http.StatusOK, updated)
	case http.MethodDelete:
		for _, sid := range s.live.Active() {
			if sid == id {
				writeProblem(w, http.StatusConflict, "session busy", "stop the active run before deleting this session")
				return
			}
		}
		n, err := s.st.DeleteSession(r.Context(), id)
		if err != nil {
			writeProblem(w, http.StatusInternalServerError, "delete failed", err.Error())
			return
		}
		if n == 0 {
			writeProblem(w, http.StatusNotFound, "not found", "no session "+id)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	default:
		writeProblem(w, http.StatusMethodNotAllowed, "method not allowed", "use GET, PATCH or DELETE")
	}
}

// handleSessionModel reads or replaces the model stored on a session. Unknown
// model identifiers are accepted when they are well formed because the catalog
// returned by /api/v1/models may not include every provider-side ID.
func (s *server) handleSessionModel(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	sess, err := s.st.GetSession(r.Context(), id)
	if err != nil {
		writeProblem(w, http.StatusNotFound, "not found", "no session "+id)
		return
	}
	switch r.Method {
	case http.MethodGet:
		s.writeSessionModel(w, sess)
	case http.MethodPut:
		var body struct {
			Model string `json:"model"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			writeProblem(w, http.StatusBadRequest, "invalid body", "invalid JSON body")
			return
		}
		model, err := normalizeSessionModel(body.Model)
		if err != nil {
			writeProblem(w, http.StatusUnprocessableEntity, "invalid model", err.Error())
			return
		}
		if err := s.st.UpdateSessionMeta(r.Context(), id, nil, &model, nil, nil); err != nil {
			writeProblem(w, http.StatusInternalServerError, "update failed", err.Error())
			return
		}
		updated, err := s.st.GetSession(r.Context(), id)
		if err != nil {
			writeProblem(w, http.StatusInternalServerError, "reload failed", err.Error())
			return
		}
		s.writeSessionModel(w, updated)
	default:
		writeProblem(w, http.StatusMethodNotAllowed, "method not allowed", "use GET or PUT")
	}
}

func (s *server) writeSessionModel(w http.ResponseWriter, sess *session.Session) {
	cfg := config.ResolveProfileFor(sess.CWD, "")
	resolved := resolveModelChoice(cfg.Model, "", sess.Model, "", os.Getenv("CREATECODE_MODEL"))
	writeJSON(w, http.StatusOK, map[string]any{
		"sessionID": sess.ID,
		"model":     resolved.Model,
		"source":    resolved.Source,
		"stored":    sess.Model,
	})
}

// handleSchedules lists (GET) or creates (POST) scheduled prompts.
// handleSchedule returns one scheduled prompt by id.
func (s *server) handleSchedule(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeProblem(w, http.StatusMethodNotAllowed, "method not allowed", "use GET")
		return
	}
	sch, err := schedule.New(s.st.DB())
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "schedules unavailable", err.Error())
		return
	}
	items, err := sch.List(r.Context(), "")
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "list failed", err.Error())
		return
	}
	id := r.PathValue("id")
	for _, it := range items {
		if it.ID == id {
			writeJSON(w, http.StatusOK, it)
			return
		}
	}
	writeProblem(w, http.StatusNotFound, "not found", "no schedule "+id)
}

// handleScheduleTrigger enqueues a scheduled prompt to run now.
func (s *server) handleScheduleTrigger(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeProblem(w, http.StatusMethodNotAllowed, "method not allowed", "use POST")
		return
	}
	if !requireIdempotencyKey(w, r) {
		return
	}
	if s.ledger == nil {
		writeProblem(w, http.StatusNotImplemented, "schedules unavailable", "no run ledger configured")
		return
	}
	sch, err := schedule.New(s.st.DB())
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "schedules unavailable", err.Error())
		return
	}
	items, err := sch.List(r.Context(), "")
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "list failed", err.Error())
		return
	}
	id := r.PathValue("id")
	for _, it := range items {
		if it.ID != id {
			continue
		}
		unlock, lockErr := s.lockPromptWorkspace(r.Context(), it.SessionID, it.Cwd)
		if lockErr != nil {
			writeProblem(w, 400, "workspace unavailable", untrustedDetail(w, lockErr))
			return
		}
		jobID, jerr := s.ledger.EnqueueJobWithAgent(r.Context(), it.SessionID, it.Prompt, it.Mode, it.Cwd, it.AgentName, "")
		unlock()
		if jerr != nil {
			writeProblem(w, http.StatusInternalServerError, "trigger failed", jerr.Error())
			return
		}
		s.emitSession(it.SessionID, "schedule", map[string]string{"id": id, "jobID": jobID, "status": "triggered"})
		writeJSON(w, http.StatusCreated, map[string]string{"jobID": jobID})
		return
	}
	writeProblem(w, http.StatusNotFound, "not found", "no schedule "+id)
}

// handleScheduleCancel cancels a scheduled prompt.
// handleNotifications lists notifications (newest first; ?unread=1 filters).
// handleNotificationDelete removes one notification.
func (s *server) handleNotificationDelete(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodDelete {
		writeProblem(w, http.StatusMethodNotAllowed, "method not allowed", "use DELETE")
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeProblem(w, http.StatusBadRequest, "invalid id", "notification id must be an integer")
		return
	}
	ok, err := s.st.DeleteNotification(r.Context(), id)
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "delete failed", err.Error())
		return
	}
	if !ok {
		writeProblem(w, http.StatusNotFound, "not found", "no notification with that id")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// handleNotificationsReadAll marks all unread notifications read.
func (s *server) handleNotificationsReadAll(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeProblem(w, http.StatusMethodNotAllowed, "method not allowed", "use POST")
		return
	}
	if !requireIdempotencyKey(w, r) {
		return
	}
	if !s.requireAdmin(w, r) {
		return
	}
	n, err := s.st.MarkAllNotificationsRead(r.Context())
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "update failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]int64{"marked": n})
}

// handleNotificationRead marks one notification read.
// handleReconcile marks runs whose lease expired as interrupted_unknown.
func (s *server) handleReconcile(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeProblem(w, http.StatusMethodNotAllowed, "method not allowed", "use POST")
		return
	}
	if s.ledger == nil {
		writeProblem(w, http.StatusNotImplemented, "reconcile unavailable", "no run ledger configured")
		return
	}
	if !requireIdempotencyKey(w, r) {
		return
	}
	if !s.requireAdmin(w, r) {
		return
	}
	runs, intents, err := s.ledger.Reconcile(r.Context(), time.Now().UnixMilli())
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "reconcile failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]int{"runs": runs, "intents": intents})
}

// handleRecovery reconciles crashed state and reports interrupted runs.
// handleTrash lists trashed sessions.
// handleTrashPurge permanently deletes all trashed sessions.
func (s *server) handleTrashPurge(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeProblem(w, http.StatusMethodNotAllowed, "method not allowed", "use POST")
		return
	}
	if !s.requireAdmin(w, r) {
		return
	}
	if !requireIdempotencyKey(w, r) {
		return
	}
	var body struct {
		Confirm bool `json:"confirm"`
	}
	if r.Body != nil {
		_ = json.NewDecoder(r.Body).Decode(&body)
	}
	if !body.Confirm {
		writeProblem(w, http.StatusBadRequest, "confirmation required", "purging the trash is irreversible; pass {\"confirm\":true}")
		return
	}
	n, err := s.st.PurgeTrashed(r.Context())
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "purge failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]int64{"purged": n})
}

// handleTrashRestore restores a trashed session.
// handleSessionTrash moves a session to the trash.
func (s *server) handleSessionTrash(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeProblem(w, http.StatusMethodNotAllowed, "method not allowed", "use POST")
		return
	}
	if !requireIdempotencyKey(w, r) {
		return
	}
	if err := s.st.SetTrashed(r.Context(), r.PathValue("id")); err != nil {
		writeProblem(w, http.StatusNotFound, "not found", err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// handleRunIntents lists the tool intents for one run.
func (s *server) handleRunIntents(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeProblem(w, http.StatusMethodNotAllowed, "method not allowed", "use GET")
		return
	}
	if s.ledger == nil {
		writeProblem(w, http.StatusNotImplemented, "runs unavailable", "no run ledger configured")
		return
	}
	items, err := s.ledger.ListIntentsByRun(r.Context(), r.PathValue("id"), parseLimit(r.URL.Query().Get("limit"), 100, 500))
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "list failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

// handleRunResume resumes only a failed bounded-goal Run whose recorded tool
// outcomes are known. The new Run is linked to the source and admitted once.
func (s *server) handleRunResume(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeProblem(w, http.StatusMethodNotAllowed, "method not allowed", "use POST")
		return
	}
	if s.ledger == nil {
		writeProblem(w, http.StatusNotImplemented, "runs unavailable", "no run ledger configured")
		return
	}
	if !requireIdempotencyKey(w, r) {
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	var body struct {
		MaxTurns int `json:"maxTurns"`
	}
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&body); err != nil {
		writeProblem(w, http.StatusBadRequest, "invalid body", "expected an optional maxTurns integer")
		return
	}
	if body.MaxTurns < 0 || body.MaxTurns > 100 {
		writeProblem(w, http.StatusBadRequest, "invalid maxTurns", "maxTurns must be zero or between 1 and 100")
		return
	}
	id := r.PathValue("id")
	parent, err := s.ledger.GetRun(r.Context(), id)
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "lookup failed", err.Error())
		return
	}
	if parent == nil {
		writeProblem(w, http.StatusNotFound, "not found", "no run "+id)
		return
	}
	plan, err := loadResumePlanFrom(r.Context(), s.st, s.ledger, s.live, id, body.MaxTurns, body.MaxTurns > 0)
	if err != nil {
		if isResumeRejected(err) {
			writeProblem(w, http.StatusConflict, "run cannot be resumed", err.Error())
		} else {
			writeProblem(w, http.StatusInternalServerError, "resume validation failed", err.Error())
		}
		return
	}
	mode := strings.TrimSpace(plan.Mode)
	if mode == "" {
		mode = agent.ModePlan
	}
	mode, err = agent.NormalizeMode(mode)
	if err != nil {
		writeProblem(w, http.StatusConflict, "run cannot be resumed", "the recorded run mode is invalid")
		return
	}
	plan.Mode = mode
	if mode == agent.ModeBuild && !s.localIPC && (s.token == "" || r.Header.Get("Authorization") != "Bearer "+s.token) {
		writeJSON(w, http.StatusForbidden, errMap(fmt.Errorf("build mode requires Authorization: Bearer $CREATECODE_TOKEN")))
		return
	}
	if !s.requireWorkspaceSession(w, r, plan.CWD, plan.SessionID) {
		return
	}
	if _, gateErr := s.checkBuildPlanGate(r, plan.SessionID, mode); gateErr != nil {
		writeProblem(w, http.StatusConflict, "plan approval required", gateErr.Error())
		return
	}
	var selectedAgent *session.AgentDef
	if name := strings.TrimSpace(plan.AgentName); name != "" {
		selectedAgent, err = s.st.GetAgent(r.Context(), name)
		if err != nil {
			if errors.Is(err, session.ErrAgentNotFound) {
				def, loadErr := agentdef.LoadAgent(plan.CWD, name)
				if loadErr != nil {
					writeProblem(w, http.StatusConflict, "agent unavailable", "the agent selected by the original run is no longer available")
					return
				}
				selectedAgent = &session.AgentDef{Name: def.Name, Model: def.Model, CWD: def.CWD, Mode: def.Mode, System: def.System}
			} else {
				writeProblem(w, http.StatusInternalServerError, "agent unavailable", "the agent selected by the original run could not be loaded")
				return
			}
		}
	}
	select {
	case s.sem <- struct{}{}:
	case <-time.After(s.wait):
		w.Header().Set("Retry-After", "1")
		w.Header().Set("Cache-Control", "no-cache")
		writeProblem(w, http.StatusServiceUnavailable, "server busy", "concurrency limit reached")
		return
	case <-r.Context().Done():
		return
	}
	unlockWorkspace, lockErr := s.lockPromptWorkspace(r.Context(), plan.SessionID, plan.CWD)
	if lockErr != nil {
		<-s.sem
		writeProblem(w, http.StatusBadRequest, "workspace unavailable", untrustedDetail(w, lockErr))
		return
	}
	releaseRun, runOK := s.lockSessionRun(plan.SessionID)
	if !runOK {
		<-s.sem
		unlockWorkspace()
		writeProblem(w, http.StatusConflict, "run in progress", "another prompt is already running in this session")
		return
	}
	runID, err := s.ledger.AdmitResumeRun(r.Context(), id, resumeInstruction, plan.CWD, mode, plan.MaxTurns)
	unlockWorkspace()
	if err != nil {
		<-s.sem
		releaseRun()
		switch {
		case errors.Is(err, run.ErrResumeAlreadyUsed):
			writeProblem(w, http.StatusConflict, "run already resumed", err.Error())
		case errors.Is(err, run.ErrResumeIneligible), errors.Is(err, run.ErrSessionRunActive):
			writeProblem(w, http.StatusConflict, "run cannot be resumed", err.Error())
		default:
			writeProblem(w, http.StatusInternalServerError, "resume admission failed", err.Error())
		}
		return
	}
	location := "/api/v1/runs/" + runID
	w.Header().Set("Location", location)
	writeJSON(w, http.StatusAccepted, map[string]string{"runID": runID, "location": location, "parentRunID": id})
	s.emitSession(plan.SessionID, "prompt", map[string]string{"runID": runID, "sessionID": plan.SessionID, "status": "accepted", "resumedFrom": id})
	s.startAsyncRun(runID, plan.SessionID, plan.CWD, resumeInstruction, nil, nil, nil, mode, "", promptPlan{Goal: plan.Goal, Done: plan.DoneCmd, MaxTurns: plan.MaxTurns}, s.actorOf(r), false, selectedAgent, func() {
		<-s.sem
		releaseRun()
	})
}

// retryPrompt builds the English instruction that resumes a failed run at the
// step that failed. The source error is capped at 500 runes.
func retryPrompt(failedTool, runError string) string {
	runError = strings.TrimSpace(runError)
	if runError == "" {
		runError = "unknown error"
	}
	runError = core.TruncateRunes(runError, 500)
	step := ""
	if tool := strings.TrimSpace(failedTool); tool != "" {
		step = fmt.Sprintf(" at the step %q", tool)
	}
	return fmt.Sprintf("The previous run stopped with an error%s: %s. Continue the original task from that step. Do not redo steps that already succeeded; check the current files first.", step, runError)
}

// handleRunRetry admits a new run that continues a failed run from its failed
// step. It mirrors handleRunResume's admission, semaphore and session-lock
// handling.
func (s *server) handleRunRetry(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeProblem(w, http.StatusMethodNotAllowed, "method not allowed", "use POST")
		return
	}
	if s.ledger == nil {
		writeProblem(w, http.StatusNotImplemented, "runs unavailable", "no run ledger configured")
		return
	}
	if !requireIdempotencyKey(w, r) {
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&struct{}{}); err != nil && !errors.Is(err, io.EOF) {
		writeProblem(w, http.StatusBadRequest, "invalid body", "expected an empty JSON object")
		return
	}
	id := r.PathValue("id")
	source, err := s.ledger.GetRun(r.Context(), id)
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "lookup failed", err.Error())
		return
	}
	if source == nil {
		writeProblem(w, http.StatusNotFound, "not found", "no run "+id)
		return
	}
	info, err := s.ledger.RetryEligibility(r.Context(), id)
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "retry validation failed", err.Error())
		return
	}
	if !info.Eligible {
		writeProblem(w, http.StatusConflict, "run cannot be retried", info.Reason)
		return
	}
	mode := strings.TrimSpace(source.Mode)
	if mode == "" {
		mode = agent.ModePlan
	}
	mode, err = agent.NormalizeMode(mode)
	if err != nil {
		writeProblem(w, http.StatusConflict, "run cannot be retried", "the recorded run mode is invalid")
		return
	}
	if mode == agent.ModeBuild && !s.localIPC && (s.token == "" || r.Header.Get("Authorization") != "Bearer "+s.token) {
		writeJSON(w, http.StatusForbidden, errMap(fmt.Errorf("build mode requires Authorization: Bearer $CREATECODE_TOKEN")))
		return
	}
	if !s.requireWorkspaceSession(w, r, source.CWD, source.SessionID) {
		return
	}
	if _, gateErr := s.checkBuildPlanGate(r, source.SessionID, mode); gateErr != nil {
		writeProblem(w, http.StatusConflict, "plan approval required", gateErr.Error())
		return
	}
	var selectedAgent *session.AgentDef
	if name := strings.TrimSpace(source.AgentName); name != "" {
		selectedAgent, err = s.st.GetAgent(r.Context(), name)
		if err != nil {
			if errors.Is(err, session.ErrAgentNotFound) {
				def, loadErr := agentdef.LoadAgent(source.CWD, name)
				if loadErr != nil {
					writeProblem(w, http.StatusConflict, "agent unavailable", "the agent selected by the original run is no longer available")
					return
				}
				selectedAgent = &session.AgentDef{Name: def.Name, Model: def.Model, CWD: def.CWD, Mode: def.Mode, System: def.System}
			} else {
				writeProblem(w, http.StatusInternalServerError, "agent unavailable", "the agent selected by the original run could not be loaded")
				return
			}
		}
	}
	prompt := retryPrompt(info.FailedTool, source.Error)
	select {
	case s.sem <- struct{}{}:
	case <-time.After(s.wait):
		w.Header().Set("Retry-After", "1")
		w.Header().Set("Cache-Control", "no-cache")
		writeProblem(w, http.StatusServiceUnavailable, "server busy", "concurrency limit reached")
		return
	case <-r.Context().Done():
		return
	}
	unlockWorkspace, lockErr := s.lockPromptWorkspace(r.Context(), source.SessionID, source.CWD)
	if lockErr != nil {
		<-s.sem
		writeProblem(w, http.StatusBadRequest, "workspace unavailable", untrustedDetail(w, lockErr))
		return
	}
	releaseRun, runOK := s.lockSessionRun(source.SessionID)
	if !runOK {
		<-s.sem
		unlockWorkspace()
		writeProblem(w, http.StatusConflict, "run in progress", "another prompt is already running in this session")
		return
	}
	runID, err := s.ledger.AdmitRetryRun(r.Context(), id, prompt, source.CWD, mode)
	unlockWorkspace()
	if err != nil {
		<-s.sem
		releaseRun()
		switch {
		case errors.Is(err, run.ErrAlreadyRetried):
			writeProblem(w, http.StatusConflict, "run already retried", "already_retried")
		case errors.Is(err, run.ErrNotRetryable):
			reason := run.RetryReason(err)
			if reason == "" {
				reason = "not_retryable"
			}
			writeProblem(w, http.StatusConflict, "run cannot be retried", reason)
		default:
			writeProblem(w, http.StatusInternalServerError, "retry admission failed", err.Error())
		}
		return
	}
	location := "/api/v1/runs/" + runID
	w.Header().Set("Location", location)
	writeJSON(w, http.StatusAccepted, map[string]string{"runID": runID, "location": location, "retriedFrom": id})
	s.emitSession(source.SessionID, "prompt", map[string]string{"runID": runID, "sessionID": source.SessionID, "status": "accepted", "retriedFrom": id})
	s.startAsyncRun(runID, source.SessionID, source.CWD, prompt, nil, nil, nil, mode, "", promptPlan{}, s.actorOf(r), false, selectedAgent, func() {
		<-s.sem
		releaseRun()
	})
}

// handleRunCancel cancels a live run, or records a stop request for a durable
// one; 404 when the run is neither live nor in the ledger.
func (s *server) handleRunCancel(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeProblem(w, http.StatusMethodNotAllowed, "method not allowed", "use POST")
		return
	}
	if s.ledger == nil {
		writeProblem(w, http.StatusNotImplemented, "runs unavailable", "no run ledger configured")
		return
	}
	id := r.PathValue("id")
	expirePendingApprovals := func() error {
		if s.st == nil {
			return nil
		}
		_, err := s.st.ExpirePendingApprovalsForRun(r.Context(), id, time.Now().UnixMilli())
		return err
	}
	if s.live.Cancel(id) {
		if err := expirePendingApprovals(); err != nil {
			writeProblem(w, http.StatusInternalServerError, "approval cleanup failed", err.Error())
			return
		}
		s.emit("cancel", map[string]string{"runID": id})
		writeJSON(w, http.StatusOK, map[string]string{"cancelled": id})
		return
	}
	rn, err := s.ledger.GetRun(r.Context(), id)
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "lookup failed", err.Error())
		return
	}
	if rn == nil {
		writeProblem(w, http.StatusNotFound, "not found", "no run "+id)
		return
	}
	if rn.Status == run.StatusPending {
		var cancelErr error
		if rn.Kind == run.KindJob {
			cancelErr = s.ledger.FinishJob(r.Context(), id, run.JobCancelled, "cancelled via API")
		} else {
			cancelErr = s.ledger.CancelPendingAgentRun(r.Context(), id, "cancelled via API")
		}
		if cancelErr != nil {
			writeProblem(w, http.StatusConflict, "cancel failed", cancelErr.Error())
			return
		}
		if err := expirePendingApprovals(); err != nil {
			writeProblem(w, http.StatusInternalServerError, "approval cleanup failed", err.Error())
			return
		}
		s.emit("cancel", map[string]string{"runID": id})
		writeJSON(w, http.StatusOK, map[string]string{"cancelled": id})
		return
	}
	if err := s.ledger.RequestStop(r.Context(), id); err != nil {
		writeProblem(w, http.StatusInternalServerError, "stop failed", err.Error())
		return
	}
	if err := expirePendingApprovals(); err != nil {
		writeProblem(w, http.StatusInternalServerError, "approval cleanup failed", err.Error())
		return
	}
	s.emit("cancel", map[string]string{"runID": id})
	writeJSON(w, http.StatusOK, map[string]string{"stopRequested": id})
}

// handleQueueRun drains queued jobs once, executing each with the server's
// runner, and returns how many were processed.
func (s *server) handleQueueRun(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeProblem(w, http.StatusMethodNotAllowed, "method not allowed", "use POST")
		return
	}
	if !requireIdempotencyKey(w, r) {
		return
	}
	if !s.requireAdmin(w, r) {
		return
	}
	if s.ledger == nil {
		writeProblem(w, http.StatusNotImplemented, "queue unavailable", "no run ledger configured")
		return
	}
	releaseSlot, err := acquireExecutionSlot(r.Context(), s.sem, s.wait)
	if err != nil {
		if errors.Is(err, errExecutionCapacity) {
			w.Header().Set("Retry-After", "1")
			writeProblem(w, http.StatusServiceUnavailable, "server busy", "concurrency limit reached")
		}
		return
	}
	defer releaseSlot()
	n, err := s.ledger.Work(r.Context(), func(ctx context.Context, j run.Job) error {
		unlock, err := s.lockPromptWorkspace(ctx, j.SessionID, j.CWD)
		if err != nil {
			return err
		}
		defer unlock()
		release, err := s.waitSessionRun(ctx, j.SessionID)
		if err != nil {
			return err
		}
		defer release()
		runCtx, cancel := context.WithCancel(core.ContextWithStopRunID(ctx, j.ID))
		defer cancel()
		s.live.Add(j.ID, j.SessionID, cancel)
		defer s.live.Remove(j.ID)
		_, _, e := s.execute(runCtx, j.SessionID, j.CWD, j.Prompt, j.Mode)
		return e
	})
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "queue failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]int{"processed": n})
}

// handleLogs returns recent runs, tool intents and jobs (optionally for one
// session) in a single combined view.
func (s *server) handleLogs(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeProblem(w, http.StatusMethodNotAllowed, "method not allowed", "use GET")
		return
	}
	if s.ledger == nil {
		writeProblem(w, http.StatusNotImplemented, "logs unavailable", "no run ledger configured")
		return
	}
	limit := parseLimit(r.URL.Query().Get("limit"), defaultLogTail, 200)
	since, err := parseLogSince(strings.TrimSpace(r.URL.Query().Get("since")))
	if err != nil && strings.TrimSpace(r.URL.Query().Get("since")) != "" {
		writeProblem(w, http.StatusBadRequest, "invalid since", err.Error())
		return
	}
	var sinceMS int64
	if !since.IsZero() {
		sinceMS = since.UnixMilli()
	}
	session := strings.TrimSpace(r.URL.Query().Get("session"))
	if session != "" {
		allowed, err := s.apiSubjectOwnsTemporarySession(r, session)
		if err != nil {
			writeProblem(w, http.StatusInternalServerError, "logs failed", "temporary session ownership could not be checked")
			return
		}
		if !allowed {
			writeProblem(w, http.StatusNotFound, "not found", "no session "+session)
			return
		}
	}
	runs, err := s.ledger.ListRunsSince(r.Context(), session, sinceMS, limit)
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "logs failed", err.Error())
		return
	}
	if session == "" {
		visible := runs[:0]
		for _, item := range runs {
			allowed, checkErr := s.apiSubjectOwnsTemporarySession(r, item.SessionID)
			if checkErr != nil {
				writeProblem(w, http.StatusInternalServerError, "logs failed", "temporary session ownership could not be checked")
				return
			}
			if allowed {
				visible = append(visible, item)
			}
		}
		runs = visible
	}
	intents, err := s.ledger.ListIntentsSince(r.Context(), session, sinceMS, limit)
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "logs failed", err.Error())
		return
	}
	if session == "" {
		visible := intents[:0]
		for _, item := range intents {
			allowed, checkErr := s.apiSubjectOwnsTemporarySession(r, item.SessionID)
			if checkErr != nil {
				writeProblem(w, http.StatusInternalServerError, "logs failed", "temporary session ownership could not be checked")
				return
			}
			if allowed {
				visible = append(visible, item)
			}
		}
		intents = visible
	}
	jobs, err := s.ledger.ListJobs(r.Context(), "")
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "logs failed", err.Error())
		return
	}
	visibleJobs := jobs[:0]
	for _, item := range jobs {
		if session != "" && item.SessionID != session {
			continue
		}
		if sinceMS > 0 && item.CreatedAt < sinceMS {
			continue
		}
		allowed, checkErr := s.apiSubjectOwnsTemporarySession(r, item.SessionID)
		if checkErr != nil {
			writeProblem(w, http.StatusInternalServerError, "logs failed", "temporary session ownership could not be checked")
			return
		}
		if allowed {
			visibleJobs = append(visibleJobs, item)
		}
	}
	events := ledgerEntriesFrom(runs, intents, visibleJobs)
	audit, err := readAuditEntries(session, sinceMS)
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "logs failed", err.Error())
		return
	}
	events = sortAndTrimLogEntries(append(events, audit...), limit)
	writeJSON(w, http.StatusOK, map[string]any{
		"runs":    runs,
		"intents": intents,
		"jobs":    visibleJobs,
		"events":  events,
	})
}

// handleProfiles lists configured config profile names.
func (s *server) handleProfiles(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeProblem(w, http.StatusMethodNotAllowed, "method not allowed", "use GET")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": config.ProfileNames(workspaceRoot(r))})
}

// handleSkills lists workspace, user and trusted plugin skills.
func (s *server) handleSkills(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeProblem(w, http.StatusMethodNotAllowed, "method not allowed", "use GET")
		return
	}
	items := skill.DiscoverWorkspace(workspaceRoot(r))
	if items == nil {
		items = []skill.Skill{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

// handleCommands lists workspace custom commands from .createcode/commands,
// .claude/commands and .opencode/commands.
func (s *server) handleCommands(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeProblem(w, http.StatusMethodNotAllowed, "method not allowed", "use GET")
		return
	}
	cmds, warnings := command.Load(workspaceRoot(r))
	items := make([]map[string]any, 0, len(cmds))
	for _, c := range cmds {
		items = append(items, map[string]any{
			"name":        c.Name,
			"description": c.Description,
			"agent":       c.Agent,
			"model":       c.Model,
			"source":      c.Source,
		})
	}
	resp := map[string]any{"items": items, "catalog": keymap.Catalog()}
	if len(warnings) > 0 {
		resp["warnings"] = warnings
	}
	writeJSON(w, http.StatusOK, resp)
}

// handleHooks lists configured tool hooks (.createcode/hooks.json and trusted
// plugin hooks).
func (s *server) handleHooks(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeProblem(w, http.StatusMethodNotAllowed, "method not allowed", "use GET")
		return
	}
	hk := hooks.Load(workspaceRoot(r))
	cfg := hk.Config()
	writeJSON(w, http.StatusOK, map[string]any{
		"pre_tool":          emptyIfNil(cfg.PreTool),
		"post_tool":         emptyIfNil(cfg.PostTool),
		"pre_compact":       emptyIfNil(cfg.PreCompact),
		"on_complete":       emptyIfNil(cfg.OnComplete),
		"pre_tool_hooks":    emptyIfNil(cfg.PreToolHooks),
		"post_tool_hooks":   emptyIfNil(cfg.PostToolHooks),
		"pre_compact_hooks": emptyIfNil(cfg.PreCompactHooks),
		"events":            emptyIfNil(hk.Events()),
		"warnings":          emptyIfNil(hk.Warnings()),
	})
}

func emptyIfNil[T any](values []T) []T {
	if values == nil {
		return []T{}
	}
	return values
}

// handleMCP lists or updates MCP servers. Env values and header values are
// secrets and are never returned.
func (s *server) handleMCP(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		s.listMCP(w, r)
	case http.MethodPut:
		s.updateMCP(w, r)
	default:
		writeProblem(w, http.StatusMethodNotAllowed, "method not allowed", "use GET or PUT")
	}
}

func mcpServerView(e mcp.Entry) map[string]any {
	keys := make([]string, 0, len(e.Config.Env))
	for k := range e.Config.Env {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	headerKeys := make([]string, 0, len(e.Config.Headers))
	for k := range e.Config.Headers {
		headerKeys = append(headerKeys, k)
	}
	sort.Strings(headerKeys)
	view := map[string]any{
		"name":       e.Name,
		"source":     e.Source,
		"transport":  e.Transport(),
		"enabled":    e.Enabled,
		"trusted":    e.Trusted,
		"needsTrust": !e.Trusted,
		"envKeys":    keys,
		"headerKeys": headerKeys,
		"native":     e.Source == mcp.SourceCreateCode || e.Source == mcp.SourceCreateCodeGen,
		"digest":     mcp.DefinitionDigest(e.Config),
	}
	command, args, url := e.Config.Command, e.Config.Args, e.Config.URL
	if e.Config.RawCommand != "" {
		command, args = e.Config.RawCommand, e.Config.RawArgs
	}
	if e.Config.RawURL != "" {
		url = e.Config.RawURL
	}
	if command != "" {
		view["command"] = command
		view["args"] = args
	}
	if url != "" {
		view["url"] = url
		view["auth"] = mcpAuthView(e.Name)
	}
	return view
}

func (s *server) listMCP(w http.ResponseWriter, r *http.Request) {
	loaded := mcp.Resolve(workspaceRoot(r))
	out := map[string]any{}
	for _, e := range loaded.Entries() {
		out[e.Name] = mcpServerView(e)
	}
	resp := map[string]any{"servers": out}
	if len(loaded.Warnings) > 0 {
		resp["warnings"] = loaded.Warnings
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *server) updateMCP(w http.ResponseWriter, r *http.Request) {
	if !s.requireAdmin(w, r) {
		return
	}
	var body struct {
		Name    string `json:"name"`
		Source  string `json:"source"`
		Digest  string `json:"digest"`
		Enabled *bool  `json:"enabled"`
		Trusted *bool  `json:"trusted"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<16)).Decode(&body); err != nil {
		writeProblem(w, http.StatusBadRequest, "invalid body", err.Error())
		return
	}
	root := workspaceRoot(r)
	entry, ok := mcp.Resolve(root).Config.Lookup(body.Name)
	if !ok {
		writeProblem(w, http.StatusNotFound, "not found", "no MCP server "+body.Name)
		return
	}
	if body.Source != "" && body.Source != entry.Source {
		writeProblem(w, http.StatusConflict, "source mismatch", "server definition changed; reload and retry")
		return
	}
	// A trust grant can carry the digest the UI saw, so a definition edited
	// between the GET and the PUT is rejected instead of being approved blind.
	if body.Trusted != nil && *body.Trusted && body.Digest != "" && body.Digest != mcp.DefinitionDigest(entry.Config) {
		writeProblem(w, http.StatusConflict, "definition changed", "server definition changed; reload and retry")
		return
	}
	native := entry.Source == mcp.SourceCreateCode || entry.Source == mcp.SourceCreateCodeGen
	if !native && body.Trusted != nil && body.Enabled != nil {
		// Trust and the enable override are separate writes; refuse a combined
		// request so a failure cannot leave one applied and report the other.
		writeProblem(w, http.StatusBadRequest, "one change at a time", "change trusted or enabled in separate requests for definitions from "+entry.Source)
		return
	}
	if body.Trusted != nil {
		// Only the user-owned definition can be trusted by its own flag; all
		// others record trust in the user allowlist (see mcp.SetTrusted). The
		// digest is rechecked under the config lock so an edit between the GET
		// and this PUT cannot be approved blind.
		if err := mcp.SetTrustedExpected(root, entry.Source, body.Name, *body.Trusted, body.Digest); err != nil {
			if errors.Is(err, mcp.ErrDefinitionChanged) {
				writeProblem(w, http.StatusConflict, "definition changed", "server definition changed; reload and retry")
				return
			}
			writeProblem(w, http.StatusInternalServerError, "update failed", err.Error())
			return
		}
	}
	if body.Enabled != nil {
		var err error
		if native {
			err = mcp.SetEnabled(root, entry.Source, body.Name, *body.Enabled)
		} else {
			// External definitions cannot store the flag inline, so the
			// user-owned override list disables the server for this workspace.
			err = mcp.SetExternalEnabled(root, entry.Source, body.Name, *body.Enabled)
		}
		if err != nil {
			writeProblem(w, http.StatusInternalServerError, "update failed", err.Error())
			return
		}
	}
	tool.RefreshMCPTools()
	updated, _ := mcp.Resolve(root).Config.Lookup(body.Name)
	writeJSON(w, http.StatusOK, mcpServerView(updated))
}

// handleRules lists file-scoped project rules (.createcode/rules/*.md).
func (s *server) handleRules(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeProblem(w, http.StatusMethodNotAllowed, "method not allowed", "use GET")
		return
	}
	fr, err := config.LoadFileRules(workspaceRoot(r))
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "rules unavailable", err.Error())
		return
	}
	rules := fr.All()
	if rules == nil {
		rules = []config.Rule{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": rules})
}

// handleMemory reads (GET) or appends (POST) project memory notes
// (.createcode/memory.md).
func (s *server) handleMemory(w http.ResponseWriter, r *http.Request) {
	if !s.requireAdmin(w, r) {
		return
	}
	dir := filepath.Join(workspaceRoot(r), ".createcode")
	path := filepath.Join(dir, "memory.md")
	switch r.Method {
	case http.MethodGet:
		data, err := os.ReadFile(path)
		text := ""
		if err == nil {
			text = string(data)
		}
		writeJSON(w, http.StatusOK, map[string]string{"text": text})
	case http.MethodPost:
		var body struct {
			Text string `json:"text"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			writeProblem(w, http.StatusBadRequest, "invalid body", "invalid JSON body")
			return
		}
		text := strings.TrimSpace(body.Text)
		if text == "" {
			writeProblem(w, http.StatusBadRequest, "invalid body", "text is required")
			return
		}
		if err := os.MkdirAll(dir, 0o755); err != nil {
			writeProblem(w, http.StatusInternalServerError, "write failed", err.Error())
			return
		}
		f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
		if err != nil {
			writeProblem(w, http.StatusInternalServerError, "write failed", err.Error())
			return
		}
		defer f.Close()
		if _, err := f.WriteString(text + "\n"); err != nil {
			writeProblem(w, http.StatusInternalServerError, "write failed", err.Error())
			return
		}
		w.WriteHeader(http.StatusNoContent)
	default:
		writeProblem(w, http.StatusMethodNotAllowed, "method not allowed", "use GET or POST")
	}
}

// handlePlugins lists workspace plugin tool definitions and Claude-style
// plugins, and updates plugin trust.
func (s *server) handlePlugins(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		s.listPlugins(w, r)
	case http.MethodPut:
		s.updatePluginTrust(w, r)
	default:
		writeProblem(w, http.StatusMethodNotAllowed, "method not allowed", "use GET or PUT")
	}
}

func claudePlugins(r *http.Request) []plugin.ClaudePlugin {
	return plugin.DiscoverClaude(workspaceRoot(r), plugin.UserRoots()...)
}

func (s *server) listPlugins(w http.ResponseWriter, r *http.Request) {
	tools := plugin.Load(workspaceRoot(r)).Tools
	if tools == nil {
		tools = []plugin.ToolDef{}
	}
	claude := make([]map[string]any, 0)
	for _, p := range claudePlugins(r) {
		claude = append(claude, claudePluginView(p))
	}
	restricted := !workspacetrust.IsTrusted(workspaceRoot(r))
	writeJSON(w, http.StatusOK, map[string]any{"items": tools, "claude": claude, "restricted": restricted})
}

type marketplacePluginView struct {
	ID               string `json:"id"`
	Name             string `json:"name"`
	Version          string `json:"version"`
	Description      string `json:"description"`
	Installed        bool   `json:"installed"`
	Enabled          bool   `json:"enabled"`
	InstalledVersion string `json:"installedVersion,omitempty"`
	UpdateAvailable  bool   `json:"updateAvailable"`
}

// handlePluginMarketplace searches the configured plugin catalog without
// exposing catalog source URLs or filesystem paths to the UI.
func (s *server) handlePluginMarketplace(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeProblem(w, http.StatusMethodNotAllowed, "method not allowed", "use GET")
		return
	}
	query := strings.TrimSpace(r.URL.Query().Get("q"))
	if len(query) > 120 {
		writeProblem(w, http.StatusBadRequest, "query too long", "search terms are limited to 120 bytes")
		return
	}
	entries, err := plugin.Catalog()
	if err != nil {
		writeProblem(w, http.StatusBadGateway, "catalog unavailable", "the configured plugin catalog could not be loaded")
		return
	}
	installed, err := plugin.List()
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "plugins unavailable", "installed plugins could not be listed")
		return
	}
	installedByID := make(map[string]plugin.Installed, len(installed))
	for _, item := range installed {
		installedByID[item.ID] = item
	}
	terms := strings.Fields(strings.ToLower(query))
	items := make([]marketplacePluginView, 0, len(entries))
	for _, entry := range entries {
		haystack := strings.ToLower(strings.Join([]string{entry.ID, entry.Name, entry.Version, entry.Description}, " "))
		match := true
		for _, term := range terms {
			if !strings.Contains(haystack, term) {
				match = false
				break
			}
		}
		if !match {
			continue
		}
		view := marketplacePluginView{ID: entry.ID, Name: entry.Name, Version: entry.Version, Description: entry.Description}
		if current, ok := installedByID[entry.ID]; ok {
			view.Installed = true
			view.Enabled = current.Enabled
			view.InstalledVersion = current.Version
			view.UpdateAvailable = current.Version != entry.Version
		}
		items = append(items, view)
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "catalogConfigured": plugin.CatalogConfigured(entries)})
}

func (s *server) handlePluginMarketplaceInstall(w http.ResponseWriter, r *http.Request) {
	s.handlePluginMarketplaceMutation(w, r, false)
}

func (s *server) handlePluginMarketplaceUpdate(w http.ResponseWriter, r *http.Request) {
	s.handlePluginMarketplaceMutation(w, r, true)
}

func (s *server) handlePluginMarketplaceEnable(w http.ResponseWriter, r *http.Request) {
	s.handlePluginMarketplaceToggle(w, r, true)
}

func (s *server) handlePluginMarketplaceDisable(w http.ResponseWriter, r *http.Request) {
	s.handlePluginMarketplaceToggle(w, r, false)
}

func (s *server) handlePluginMarketplaceToggle(w http.ResponseWriter, r *http.Request, enabled bool) {
	if r.Method != http.MethodPost {
		writeProblem(w, http.StatusMethodNotAllowed, "method not allowed", "use POST")
		return
	}
	if !requireIdempotencyKey(w, r) || !s.requireAdmin(w, r) {
		return
	}
	id := strings.TrimSpace(r.PathValue("id"))
	installed, err := plugin.List()
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "plugins unavailable", "installed plugins could not be listed")
		return
	}
	var current *plugin.Installed
	for i := range installed {
		if installed[i].ID == id {
			current = &installed[i]
			break
		}
	}
	if current == nil {
		writeProblem(w, http.StatusNotFound, "plugin not installed", "install the catalog plugin first")
		return
	}
	if enabled {
		err = plugin.Enable(id)
	} else {
		err = plugin.Disable(id)
	}
	if err != nil {
		writeProblem(w, http.StatusBadRequest, "plugin state update failed", "the installed plugin could not be enabled or disabled")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"id": id, "enabled": enabled})
}

func (s *server) handlePluginMarketplaceMutation(w http.ResponseWriter, r *http.Request, update bool) {
	if r.Method != http.MethodPost {
		writeProblem(w, http.StatusMethodNotAllowed, "method not allowed", "use POST")
		return
	}
	if !requireIdempotencyKey(w, r) || !s.requireAdmin(w, r) {
		return
	}
	id := strings.TrimSpace(r.PathValue("id"))
	catalog, err := plugin.Catalog()
	if err != nil {
		writeProblem(w, http.StatusBadGateway, "catalog unavailable", "the configured plugin catalog could not be loaded")
		return
	}
	var catalogVersion string
	for _, entry := range catalog {
		if entry.ID == id {
			catalogVersion = entry.Version
			break
		}
	}
	if catalogVersion == "" {
		writeProblem(w, http.StatusNotFound, "plugin not found", "no matching catalog plugin was found")
		return
	}
	installed, err := plugin.List()
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "plugins unavailable", "installed plugins could not be listed")
		return
	}
	current := (*plugin.Installed)(nil)
	for i := range installed {
		if installed[i].ID == id {
			current = &installed[i]
			break
		}
	}
	if update && current == nil {
		writeProblem(w, http.StatusNotFound, "plugin not installed", "install the catalog plugin before updating it")
		return
	}
	if !update && current != nil {
		writeJSON(w, http.StatusOK, marketplaceMutationResult(*current, false))
		return
	}
	if update && current != nil && current.Version == catalogVersion {
		writeJSON(w, http.StatusOK, marketplaceMutationResult(*current, false))
		return
	}
	if err := plugin.Install(id, update); err != nil {
		if !update {
			if installedAfter, listErr := plugin.List(); listErr == nil {
				for _, item := range installedAfter {
					if item.ID == id {
						writeJSON(w, http.StatusOK, marketplaceMutationResult(item, false))
						return
					}
				}
			}
		}
		status := http.StatusBadRequest
		if strings.Contains(err.Error(), "not found") {
			status = http.StatusNotFound
		} else if update && current != nil {
			status = http.StatusBadGateway
		}
		writeProblem(w, status, "plugin operation failed", "the catalog package could not be installed; check the catalog entry and archive")
		return
	}
	installed, err = plugin.List()
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "plugins unavailable", "the installed plugin could not be read back")
		return
	}
	for _, item := range installed {
		if item.ID == id {
			writeJSON(w, http.StatusOK, marketplaceMutationResult(item, update))
			return
		}
	}
	writeProblem(w, http.StatusInternalServerError, "install incomplete", "the plugin was not visible after installation")
}

func marketplaceMutationResult(item plugin.Installed, changed bool) map[string]any {
	return map[string]any{"id": item.ID, "name": item.Name, "version": item.Version, "installed": true, "enabled": item.Enabled, "updated": changed}
}

func claudePluginView(p plugin.ClaudePlugin) map[string]any {
	warnings := p.Warnings
	if warnings == nil {
		warnings = []string{}
	}
	// Every listed plugin carries its digest, so a trust grant from the UI is
	// always bound to the content that was shown, enabled or not.
	digest := plugin.PluginDigest(p)
	return map[string]any{
		"name":          p.Name,
		"description":   p.Description,
		"version":       p.Version,
		"dir":           p.Dir,
		"enabled":       p.Enabled,
		"trusted":       p.Trusted,
		"digest":        digest,
		"commands":      p.Commands,
		"skills":        p.Skills,
		"agents":        p.Agents,
		"warnings":      warnings,
		"hasHooks":      isRegularFile(p.HooksPath),
		"hasMCPServers": isRegularFile(p.MCPServersPath),
	}
}

func isRegularFile(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}

func (s *server) updatePluginTrust(w http.ResponseWriter, r *http.Request) {
	if !s.requireAdmin(w, r) {
		return
	}
	var body struct {
		Name    string `json:"name"`
		Trusted *bool  `json:"trusted"`
		Digest  string `json:"digest"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<16)).Decode(&body); err != nil {
		writeProblem(w, http.StatusBadRequest, "invalid body", err.Error())
		return
	}
	name := strings.TrimSpace(body.Name)
	if name == "" || body.Trusted == nil {
		writeProblem(w, http.StatusBadRequest, "invalid body", "name and trusted are required")
		return
	}
	known := false
	for _, p := range claudePlugins(r) {
		if p.Name == name {
			known = true
			break
		}
	}
	if !known {
		writeProblem(w, http.StatusNotFound, "not found", "no plugin "+name)
		return
	}
	if err := plugin.SetTrustedExpected(workspaceRoot(r), name, *body.Trusted, body.Digest); err != nil {
		if errors.Is(err, plugin.ErrPluginChanged) {
			writeProblem(w, http.StatusConflict, "plugin changed", "plugin content changed; reload and retry")
			return
		}
		writeProblem(w, http.StatusInternalServerError, "update failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"name": name, "trusted": *body.Trusted})
}

// handlePreview returns the preview URL for the detected dev server.
func (s *server) handlePreview(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeProblem(w, http.StatusMethodNotAllowed, "method not allowed", "use GET")
		return
	}
	root := workspaceRoot(r)
	if !s.requireWorkspaceSession(w, r, root, r.URL.Query().Get("sessionID")) {
		return
	}
	srv, ok := devserver.Detect(root)
	url := ""
	if ok {
		url = srv.PreviewURL()
	}
	writeJSON(w, http.StatusOK, map[string]any{"detected": ok, "url": url, "server": srv, "workspaceTrusted": workspacetrust.IsTrusted(root)})
}

// handleScreenshot captures a URL by running the configured screenshot command
// (CREATECODE_SCREENSHOT_CMD) with {url}/{out} placeholders substituted.
func (s *server) handleScreenshot(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeProblem(w, http.StatusMethodNotAllowed, "method not allowed", "use POST")
		return
	}
	if !requireIdempotencyKey(w, r) {
		return
	}
	if !s.requireAdmin(w, r) {
		return
	}
	shellCmd := strings.TrimSpace(os.Getenv("CREATECODE_SCREENSHOT_CMD"))
	if shellCmd == "" {
		writeProblem(w, http.StatusNotImplemented, "screenshot unavailable", "set CREATECODE_SCREENSHOT_CMD")
		return
	}
	var body struct {
		Cwd string `json:"cwd"`
		URL string `json:"url"`
		Out string `json:"out"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeProblem(w, http.StatusBadRequest, "invalid body", "invalid JSON body")
		return
	}
	if strings.TrimSpace(body.URL) == "" {
		writeProblem(w, http.StatusBadRequest, "invalid body", "url is required")
		return
	}
	root := strings.TrimSpace(body.Cwd)
	if root == "" {
		root = workspaceRoot(r)
	}
	out := strings.TrimSpace(body.Out)
	if out == "" {
		out = filepath.Join(root, "screenshot.png")
	}
	quotedURL, ok := quoteShellArg(body.URL)
	if !ok {
		writeProblem(w, http.StatusBadRequest, "invalid url", "url contains unsupported characters")
		return
	}
	quotedOut, ok := quoteShellArg(out)
	if !ok {
		writeProblem(w, http.StatusBadRequest, "invalid out", "out contains unsupported characters")
		return
	}
	shellCmd = strings.ReplaceAll(shellCmd, "{url}", quotedURL)
	shellCmd = strings.ReplaceAll(shellCmd, "{out}", quotedOut)
	res, err := tool.RunShellWithEnv(r.Context(), root, shellCmd, tool.SanitizedEnv())
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "screenshot failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"isError": res.IsError, "output": res.Output, "out": out})
}

// handleAttachmentsRender loads files and renders the prompt with them embedded.
func (s *server) handleAttachmentsRender(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeProblem(w, http.StatusMethodNotAllowed, "method not allowed", "use POST")
		return
	}
	var body struct {
		Cwd         string   `json:"cwd"`
		SessionID   string   `json:"sessionID"`
		Paths       []string `json:"paths"`
		Images      []string `json:"images"`
		PDFs        []string `json:"pdfs"`
		Offices     []string `json:"offices"`
		OfficeFiles []struct {
			Name string `json:"name"`
			Data string `json:"data"`
		} `json:"officeFiles"`
		Prompt               string `json:"prompt"`
		IncludeImagePreviews *bool  `json:"includeImagePreviews"`
		IncludePDFBytes      *bool  `json:"includePDFBytes"`
	}
	r.Body = http.MaxBytesReader(w, r.Body, 30<<20)
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			writeProblem(w, http.StatusRequestEntityTooLarge, "request too large", "attachment request exceeds 30 MiB")
		} else {
			writeProblem(w, http.StatusBadRequest, "invalid body", "invalid JSON body")
		}
		return
	}
	if len(body.Paths) > 32 || len(body.Images) > maxPromptImages || len(body.PDFs) > 4 || len(body.Offices)+len(body.OfficeFiles) > 8 {
		writeProblem(w, http.StatusBadRequest, "too many attachments", "attachment count exceeds the supported limit")
		return
	}
	if len(body.Paths) == 0 && len(body.Images) == 0 && len(body.PDFs) == 0 && len(body.Offices) == 0 && len(body.OfficeFiles) == 0 {
		writeProblem(w, http.StatusBadRequest, "invalid body", "paths, images, pdfs, or offices is required")
		return
	}
	root := strings.TrimSpace(body.Cwd)
	if root == "" {
		root = workspaceRoot(r)
	}
	if !s.requireWorkspaceSession(w, r, root, body.SessionID) {
		return
	}
	files, err := attach.Load(root, body.Paths)
	if err != nil {
		writeProblem(w, http.StatusBadRequest, "render failed", err.Error())
		return
	}
	images, err := loadPromptImages(root, body.Images)
	if err != nil {
		writeProblem(w, http.StatusBadRequest, "render failed", err.Error())
		return
	}
	pdfs, err := attach.LoadPDFs(root, body.PDFs)
	if err != nil {
		writeProblem(w, http.StatusBadRequest, "render failed", err.Error())
		return
	}
	officeFiles, err := attach.LoadOffice(root, body.Offices)
	if err != nil {
		writeProblem(w, http.StatusBadRequest, "render failed", err.Error())
		return
	}
	var officeUploadBytes int
	for _, upload := range body.OfficeFiles {
		if len(upload.Data) > ((20<<20)+2)/3*4 {
			writeProblem(w, http.StatusRequestEntityTooLarge, "office too large", "Office files are limited to 20 MiB each")
			return
		}
		data, decodeErr := base64.StdEncoding.DecodeString(upload.Data)
		if decodeErr != nil {
			writeProblem(w, http.StatusBadRequest, "invalid Office upload", "Office file data is not valid base64")
			return
		}
		officeUploadBytes += len(data)
		if officeUploadBytes > 20<<20 {
			writeProblem(w, http.StatusRequestEntityTooLarge, "office uploads too large", "Office uploads are limited to 20 MiB total")
			return
		}
		file, parseErr := attach.OfficeFromBytes(upload.Name, data)
		if parseErr != nil {
			writeProblem(w, http.StatusBadRequest, "Office extraction failed", parseErr.Error())
			return
		}
		officeFiles = append(officeFiles, file)
	}
	for _, file := range files {
		if !s.authorizeBackupRead(w, r, []byte(file.Content)) {
			return
		}
	}
	for _, image := range images {
		if !s.authorizeBackupRead(w, r, image.Data) {
			return
		}
	}
	for _, pdf := range pdfs {
		if !s.authorizeBackupRead(w, r, pdf.Data) {
			return
		}
	}
	for _, office := range officeFiles {
		if !s.authorizeBackupRead(w, r, []byte(office.Content)) {
			return
		}
	}
	files = append(files, officeFiles...)
	rendered := attach.Render(body.Prompt, files)
	includeImagePreviews := body.IncludeImagePreviews == nil || *body.IncludeImagePreviews
	includePDFBytes := body.IncludePDFBytes == nil || *body.IncludePDFBytes
	parts := make([]provider.ContentPart, 0, len(images)+1)
	if strings.TrimSpace(rendered) != "" {
		parts = append(parts, provider.TextPart(rendered))
	}
	pdfPayloads := make([]map[string]string, 0, len(pdfs))
	if includeImagePreviews {
		for _, image := range images {
			parts = append(parts, image.ContentPart())
		}
	}
	if includePDFBytes {
		for _, pdf := range pdfs {
			pdfPayloads = append(pdfPayloads, map[string]string{"path": pdf.Path, "data": base64.StdEncoding.EncodeToString(pdf.Data)})
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"rendered": rendered, "parts": parts, "pdfs": pdfPayloads})
}

// handleModelsRefresh queries the provider's live model list.
func (s *server) handleModelsRefresh(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeProblem(w, http.StatusMethodNotAllowed, "method not allowed", "use POST")
		return
	}
	cfg := config.ResolveProfileFor(workspaceRoot(r), "")
	ids, err := model.FetchIDsForModel(r.Context(), cfg.BaseURL, cfg.APIKey, cfg.Model)
	if err != nil {
		writeProblem(w, http.StatusBadGateway, "model refresh failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ids": ids})
}

// handleTools lists the tools in the default registry for a workspace.
func (s *server) handleTools(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeProblem(w, http.StatusMethodNotAllowed, "method not allowed", "use GET")
		return
	}
	ws, err := tool.NewWorkspace(workspaceRoot(r))
	if err != nil {
		writeProblem(w, http.StatusBadRequest, "invalid workspace", untrustedDetail(w, err))
		return
	}
	type toolInfo struct {
		Name        string `json:"name"`
		Description string `json:"description"`
	}
	items := []toolInfo{}
	registry := tool.DefaultRegistry(ws)
	registry.Add(&tool.PlanTool{})
	registry.Add(&tool.PlanWriteTool{WS: ws})
	for _, t := range registry.All() {
		items = append(items, toolInfo{Name: t.Name(), Description: t.Description()})
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

// handleModels lists the model catalog.
func (s *server) handleModels(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeProblem(w, http.StatusMethodNotAllowed, "method not allowed", "use GET")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": model.All()})
}

// handleSettings returns the resolved settings with secrets omitted (only
// whether a key/token is configured).
func (s *server) handleSettings(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		s.writeSettingsResponse(w, r)
	case http.MethodPut:
		s.handleUserSettingsUpdate(w, r)
	default:
		w.Header().Set("Allow", "GET, PUT")
		writeProblem(w, http.StatusMethodNotAllowed, "method not allowed", "use GET or PUT")
	}
}

// handleCredentials lists masked stored provider keys or appends a new key to
// the named provider pool. Raw secrets are accepted only by POST and never
// returned. All operations require an administrator token when auth is on.
func (s *server) handleCredentials(w http.ResponseWriter, r *http.Request) {
	if !s.requireAdmin(w, r) {
		return
	}
	switch r.Method {
	case http.MethodGet:
		groups, err := config.SecretKeyGroups()
		if err != nil {
			writeProblem(w, http.StatusInternalServerError, "credential listing failed", "could not read stored credentials")
			return
		}
		type keyInfo struct {
			Index  int    `json:"index"`
			Masked string `json:"masked"`
		}
		type groupInfo struct {
			Provider string    `json:"provider"`
			Keys     []keyInfo `json:"keys"`
		}
		items := make([]groupInfo, 0, len(groups))
		for _, group := range groups {
			keys := make([]keyInfo, 0, len(group.Keys))
			for i, key := range group.Keys {
				keys = append(keys, keyInfo{Index: i + 1, Masked: config.MaskSecret(key)})
			}
			items = append(items, groupInfo{Provider: group.Provider, Keys: keys})
		}
		writeJSON(w, http.StatusOK, map[string]any{"items": items})
	case http.MethodPost:
		var input struct {
			Provider string `json:"provider"`
			APIKey   string `json:"apiKey"`
		}
		decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16*1024))
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&input); err != nil {
			writeProblem(w, http.StatusBadRequest, "invalid credential", "expected a provider and one API key")
			return
		}
		if err := decoder.Decode(&struct{}{}); err != io.EOF {
			writeProblem(w, http.StatusBadRequest, "invalid credential", "request must contain exactly one JSON object")
			return
		}
		input.Provider = strings.TrimSpace(input.Provider)
		if input.Provider == "" {
			input.Provider = config.DefaultSecretName
		}
		if keys, err := config.KeyPool(input.Provider); err == nil {
			for i, key := range keys {
				if key == input.APIKey {
					writeJSON(w, http.StatusOK, map[string]any{"provider": input.Provider, "index": i + 1, "masked": config.MaskSecret(key), "alreadyStored": true})
					return
				}
			}
		}
		index, err := config.AddSecretKey(input.Provider, input.APIKey)
		if err != nil {
			writeProblem(w, http.StatusBadRequest, "invalid credential", "provider name or API key is invalid")
			return
		}
		writeJSON(w, http.StatusCreated, map[string]any{"provider": input.Provider, "index": index, "masked": config.MaskSecret(input.APIKey), "alreadyStored": false})
	default:
		writeProblem(w, http.StatusMethodNotAllowed, "method not allowed", "use GET or POST")
	}
}

// handleCredential removes one key from a provider pool by its displayed
// 1-based index. It never returns or logs the removed value.
func (s *server) handleCredential(w http.ResponseWriter, r *http.Request) {
	if !s.requireAdmin(w, r) {
		return
	}
	if r.Method != http.MethodDelete {
		writeProblem(w, http.StatusMethodNotAllowed, "method not allowed", "use DELETE")
		return
	}
	index, err := strconv.Atoi(r.PathValue("index"))
	if err != nil || index < 1 {
		writeProblem(w, http.StatusBadRequest, "invalid key index", "key index must be a positive integer")
		return
	}
	provider := r.PathValue("provider")
	if _, err := config.RemoveSecretKeys(provider, index); err != nil {
		writeProblem(w, http.StatusBadRequest, "credential removal failed", "provider or key index is invalid")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"provider": provider, "index": index, "removed": true})
}

// handleAgents lists (GET) or creates (POST) custom agent definitions.
func (s *server) handleAgents(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		list, err := s.st.ListAgents(r.Context())
		if err != nil {
			writeProblem(w, http.StatusInternalServerError, "list failed", err.Error())
			return
		}
		root := workspaceRoot(r)
		fileItems := make([]map[string]any, 0)
		if names, err := agentdef.List(root); err == nil {
			for _, name := range names {
				def, err := agentdef.Load(root, name)
				if err != nil {
					continue
				}
				fileItems = append(fileItems, map[string]any{
					"name":        def.Name,
					"model":       def.Model,
					"mode":        def.Mode,
					"description": def.Description,
				})
			}
		}
		pluginItems := make([]map[string]any, 0)
		for _, def := range agentdef.ListPlugins(root) {
			pluginItems = append(pluginItems, map[string]any{
				"name":   def.Name,
				"model":  def.Model,
				"mode":   def.Mode,
				"plugin": def.Name[:strings.Index(def.Name, ":")],
			})
		}
		writeJSON(w, http.StatusOK, map[string]any{"items": list, "fileItems": fileItems, "pluginItems": pluginItems})
	case http.MethodPost:
		if !requireIdempotencyKey(w, r) {
			return
		}
		var body struct {
			Name   string `json:"name"`
			Model  string `json:"model"`
			Cwd    string `json:"cwd"`
			Mode   string `json:"mode"`
			System string `json:"system"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			writeProblem(w, http.StatusBadRequest, "invalid body", "invalid JSON body")
			return
		}
		if strings.TrimSpace(body.Name) == "" {
			writeProblem(w, http.StatusBadRequest, "invalid body", "name is required")
			return
		}
		id, err := s.st.CreateAgent(r.Context(), body.Name, body.Model, body.Cwd, body.Mode, body.System)
		if err != nil {
			writeProblem(w, http.StatusBadRequest, "create failed", err.Error())
			return
		}
		writeJSON(w, http.StatusCreated, map[string]any{"id": id, "name": body.Name})
	default:
		writeProblem(w, http.StatusMethodNotAllowed, "method not allowed", "use GET or POST")
	}
}

// handleAgentDuplicate copies an agent definition to a new name.
func (s *server) handleAgentDuplicate(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeProblem(w, http.StatusMethodNotAllowed, "method not allowed", "use POST")
		return
	}
	if !requireIdempotencyKey(w, r) {
		return
	}
	var body struct {
		To string `json:"to"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeProblem(w, http.StatusBadRequest, "invalid body", "invalid JSON body")
		return
	}
	if strings.TrimSpace(body.To) == "" {
		writeProblem(w, http.StatusBadRequest, "invalid body", "to is required")
		return
	}
	src, err := s.st.GetAgent(r.Context(), r.PathValue("name"))
	if err != nil || src == nil {
		writeProblem(w, http.StatusNotFound, "not found", "no agent "+r.PathValue("name"))
		return
	}
	id, err := s.st.CreateAgent(r.Context(), body.To, src.Model, src.CWD, src.Mode, src.System)
	if err != nil {
		writeProblem(w, http.StatusBadRequest, "duplicate failed", err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, map[string]string{"id": id, "name": body.To})
}

// handleAgentItem reads (GET) or removes (DELETE) one agent by name.
func (s *server) handleAgentItem(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	switch r.Method {
	case http.MethodGet:
		ag, err := s.st.GetAgent(r.Context(), name)
		if err != nil || ag == nil {
			writeProblem(w, http.StatusNotFound, "not found", "no agent "+name)
			return
		}
		w.Header().Set("ETag", agentETag(ag))
		writeJSON(w, http.StatusOK, ag)
	case http.MethodPut:
		if !requireIdempotencyKey(w, r) {
			return
		}
		match := strings.TrimSpace(r.Header.Get("If-Match"))
		if match == "" {
			writeProblem(w, http.StatusPreconditionRequired, "precondition required", "If-Match is required for agent updates")
			return
		}
		expectedUpdatedAt, valid := parseAgentETag(match)
		if !valid {
			writeProblem(w, http.StatusPreconditionFailed, "precondition failed", "the If-Match validator does not match")
			return
		}
		var body struct {
			Model  string `json:"model"`
			Cwd    string `json:"cwd"`
			Mode   string `json:"mode"`
			System string `json:"system"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			writeProblem(w, http.StatusBadRequest, "invalid body", "invalid JSON body")
			return
		}
		if body.Mode != "" && body.Mode != "plan" && body.Mode != "build" {
			writeProblem(w, http.StatusBadRequest, "invalid body", "mode must be plan or build")
			return
		}
		if err := s.st.UpdateAgentIfMatch(r.Context(), name, body.Model, body.Cwd, body.Mode, body.System, expectedUpdatedAt); err != nil {
			switch {
			case errors.Is(err, session.ErrAgentConflict):
				writeProblem(w, http.StatusPreconditionFailed, "precondition failed", "the agent changed since it was read")
			case errors.Is(err, session.ErrAgentNotFound):
				writeProblem(w, http.StatusNotFound, "not found", "no agent "+name)
			default:
				writeProblem(w, http.StatusInternalServerError, "update failed", err.Error())
			}
			return
		}
		updated, err := s.st.GetAgent(r.Context(), name)
		if err != nil || updated == nil {
			writeProblem(w, http.StatusInternalServerError, "update failed", "could not read the updated agent")
			return
		}
		w.Header().Set("ETag", agentETag(updated))
		writeJSON(w, http.StatusOK, updated)
	case http.MethodDelete:
		if ag, err := s.st.GetAgent(r.Context(), name); err != nil || ag == nil {
			writeProblem(w, http.StatusNotFound, "not found", "no agent "+name)
			return
		}
		if err := s.st.DeleteAgent(r.Context(), name); err != nil {
			writeProblem(w, http.StatusInternalServerError, "delete failed", err.Error())
			return
		}
		w.WriteHeader(http.StatusNoContent)
	default:
		writeProblem(w, http.StatusMethodNotAllowed, "method not allowed", "use GET, PUT, or DELETE")
	}
}

func agentETag(agent *session.AgentDef) string {
	return fmt.Sprintf(`"agent-%d"`, agent.UpdatedAt)
}

func parseAgentETag(value string) (int64, bool) {
	const prefix = `"agent-`
	if !strings.HasPrefix(value, prefix) || !strings.HasSuffix(value, `"`) {
		return 0, false
	}
	updatedAt, err := strconv.ParseInt(strings.TrimSuffix(strings.TrimPrefix(value, prefix), `"`), 10, 64)
	return updatedAt, err == nil && updatedAt >= 0
}

// handleProjects lists (GET) or tracks (POST) workspaces.
func (s *server) handleProjects(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		list, err := s.st.ListProjects(r.Context())
		if err != nil {
			writeProblem(w, http.StatusInternalServerError, "list failed", err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"items": list})
	case http.MethodPost:
		if !requireIdempotencyKey(w, r) {
			return
		}
		var body struct {
			Path string `json:"path"`
			Name string `json:"name"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			writeProblem(w, http.StatusBadRequest, "invalid body", "invalid JSON body")
			return
		}
		if strings.TrimSpace(body.Path) == "" {
			writeProblem(w, http.StatusBadRequest, "invalid body", "path is required")
			return
		}
		if err := s.st.UpsertProject(r.Context(), body.Path, body.Name); err != nil {
			writeProblem(w, http.StatusBadRequest, "upsert failed", err.Error())
			return
		}
		writeJSON(w, http.StatusCreated, map[string]any{"path": body.Path})
	case http.MethodDelete:
		path := strings.TrimSpace(r.URL.Query().Get("path"))
		if path == "" {
			writeProblem(w, http.StatusBadRequest, "invalid path", "path query parameter required")
			return
		}
		if err := s.st.DeleteProject(r.Context(), path); err != nil {
			writeProblem(w, http.StatusNotFound, "not found", err.Error())
			return
		}
		w.WriteHeader(http.StatusNoContent)
	default:
		writeProblem(w, http.StatusMethodNotAllowed, "method not allowed", "use GET, POST or DELETE")
	}
}

// handleProjectFavorite pins or unpins a tracked workspace.
func (s *server) handleProjectFavorite(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeProblem(w, http.StatusMethodNotAllowed, "method not allowed", "use POST")
		return
	}
	var body struct {
		Path     string `json:"path"`
		Favorite bool   `json:"favorite"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeProblem(w, http.StatusBadRequest, "invalid body", "invalid JSON body")
		return
	}
	if strings.TrimSpace(body.Path) == "" {
		writeProblem(w, http.StatusBadRequest, "invalid body", "path is required")
		return
	}
	if err := s.st.SetProjectFavorite(r.Context(), body.Path, body.Favorite); err != nil {
		writeProblem(w, http.StatusBadRequest, "update failed", err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// handleSessionImport imports a session export, returning the new session id.
// handleSessionExport returns a session export; ?sanitize=1 redacts secrets.
// handleSessionMessages lists (GET) or appends (POST) a session's messages.
func (s *server) handleSessionMessages(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	switch r.Method {
	case http.MethodGet:
		msgs, err := s.st.Messages(r.Context(), id)
		if err != nil {
			writeProblem(w, http.StatusInternalServerError, "list failed", err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"items": msgs})
	case http.MethodPost:
		if !requireIdempotencyKey(w, r) {
			return
		}
		var body struct {
			Messages []struct {
				Role    string `json:"role"`
				Content string `json:"content"`
			} `json:"messages"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			writeProblem(w, http.StatusBadRequest, "invalid body", "invalid JSON body")
			return
		}
		if len(body.Messages) == 0 {
			writeProblem(w, http.StatusBadRequest, "invalid body", "messages must not be empty")
			return
		}
		msgs := make([]provider.Message, 0, len(body.Messages))
		for _, m := range body.Messages {
			if strings.TrimSpace(m.Content) == "" {
				writeProblem(w, http.StatusBadRequest, "invalid body", "message content must not be empty")
				return
			}
			msgs = append(msgs, provider.Message{Role: provider.Role(m.Role), Content: m.Content})
		}
		if err := s.st.AppendMessages(r.Context(), id, msgs); err != nil {
			writeProblem(w, http.StatusBadRequest, "append failed", err.Error())
			return
		}
		// Notify connected readers to reload the committed snapshot. Keep message
		// bodies out of the global/native event stream.
		s.emitSession(id, "message", map[string]any{"session": id, "appended": len(msgs)})
		writeJSON(w, http.StatusCreated, map[string]int{"appended": len(msgs)})
	default:
		writeProblem(w, http.StatusMethodNotAllowed, "method not allowed", "use GET or POST")
	}
}

// handleSessionCompact summarizes a session into a compaction event. Messages
// are kept; later prompts read the compacted view.
func (s *server) handleSessionCompact(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if r.Method != http.MethodPost {
		writeProblem(w, http.StatusMethodNotAllowed, "method not allowed", "use POST")
		return
	}
	var body struct {
		Focus string `json:"focus"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil && !errors.Is(err, io.EOF) {
		writeProblem(w, http.StatusBadRequest, "invalid body", "invalid JSON body")
		return
	}
	ctx := r.Context()
	sess, err := s.st.GetSession(ctx, id)
	if err != nil {
		writeProblem(w, http.StatusNotFound, "not found", "no session "+id)
		return
	}
	history, err := s.st.History(ctx, id)
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "load failed", err.Error())
		return
	}
	if len(history) < 4 {
		writeProblem(w, http.StatusBadRequest, "nothing to compact", "the session has fewer than 4 messages")
		return
	}
	cwd := sess.CWD
	if cwd == "" {
		cwd, _ = os.Getwd()
	}
	cfg, err := config.LoadFor(cwd)
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "provider unavailable", err.Error())
		return
	}
	cfg.Model = resolveConfiguredModel(cfg.Model, sess.Model).Model
	resp, err := provider.NewWithKeys(cfg.BaseURL, configKeyPool(cfg)).Chat(ctx, cfg.Model,
		[]provider.Message{{Role: provider.RoleUser, Content: compactionPrompt(body.Focus, history)}}, nil)
	if err != nil || resp == nil || len(resp.Choices) == 0 {
		writeProblem(w, http.StatusBadGateway, "compaction failed", "the provider did not return a summary")
		return
	}
	summary := truncateRunes(strings.TrimSpace(resp.Choices[0].Message.Content), 8000)
	if summary == "" {
		writeProblem(w, http.StatusBadGateway, "compaction failed", "the provider returned an empty summary")
		return
	}
	stored, err := s.st.Messages(ctx, id)
	if err != nil || len(stored) == 0 {
		writeProblem(w, http.StatusInternalServerError, "load failed", "the session messages could not be read")
		return
	}
	through := int64(stored[len(stored)-1].Seq)
	if err := s.st.SaveCompaction(ctx, id, session.Compaction{
		ThroughSeq: through,
		Summary:    summary,
		CreatedAt:  time.Now().UnixMilli(),
	}); err != nil {
		writeProblem(w, http.StatusInternalServerError, "save failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"summary":          summary,
		"through_seq":      through,
		"dropped_messages": len(history),
	})
}

func compactionPrompt(focus string, history []provider.Message) string {
	var sb strings.Builder
	sb.WriteString("Summarize the conversation below so work can continue. Keep decisions made, pending work, and constraints (file paths, commands, requirements). Be concise.\n")
	if f := strings.TrimSpace(focus); f != "" {
		sb.WriteString("Focus: ")
		sb.WriteString(f)
		sb.WriteString("\n")
	}
	sb.WriteString("\nConversation:\n")
	for _, m := range history {
		sb.WriteString(string(m.Role))
		sb.WriteString(": ")
		sb.WriteString(m.Content)
		sb.WriteString("\n")
	}
	return sb.String()
}

// handleSessionMessageEdit reads (GET) or replaces (PATCH/PUT) one message's
// content (e.g. editing a stored summary). Updates require a strong If-Match.
func (s *server) handleSessionMessageEdit(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	seq, err := strconv.Atoi(r.PathValue("seq"))
	if err != nil {
		writeProblem(w, http.StatusBadRequest, "invalid seq", "seq must be an integer")
		return
	}
	msgs, err := s.st.Messages(r.Context(), id)
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "load failed", err.Error())
		return
	}
	var current *session.StoredMessage
	for i := range msgs {
		if msgs[i].Seq == seq {
			current = &msgs[i]
			break
		}
	}
	if current == nil {
		writeProblem(w, http.StatusNotFound, "not found", "no such message")
		return
	}
	switch r.Method {
	case http.MethodGet:
		if r.URL.Query().Get("includeInlineImages") == "1" {
			type inlineImagePreview struct {
				Index     int    `json:"index"`
				MediaType string `json:"mediaType"`
				Data      string `json:"data"`
			}
			previews := make([]inlineImagePreview, 0)
			for index, path := range current.Attachments {
				if !strings.HasPrefix(path, "browser-upload/") && !strings.HasPrefix(path, "browser-preview/") {
					continue
				}
				mediaType, data, imageErr := s.st.InlineImageByPath(r.Context(), id, path)
				if imageErr != nil {
					writeProblem(w, http.StatusInternalServerError, "image preview unavailable", "stored image preview could not be loaded")
					return
				}
				if len(data) == 0 || !strings.HasPrefix(mediaType, "image/") {
					continue
				}
				previews = append(previews, inlineImagePreview{Index: index, MediaType: mediaType, Data: base64.StdEncoding.EncodeToString(data)})
			}
			writeJSON(w, http.StatusOK, map[string]any{"message": current, "inlineImages": previews})
			return
		}
		w.Header().Set("ETag", `"`+hashToken(current.Message.Content)+`"`)
		writeJSON(w, http.StatusOK, current)
	case http.MethodPatch, http.MethodPut:
		im := strings.TrimSpace(r.Header.Get("If-Match"))
		if im == "" {
			writeProblem(w, http.StatusPreconditionRequired, "precondition required", "If-Match is required for updates")
			return
		}
		if im != "*" && im != `"`+hashToken(current.Message.Content)+`"` {
			writeProblem(w, http.StatusPreconditionFailed, "precondition failed", "the If-Match validator does not match")
			return
		}
		var body struct {
			Content string `json:"content"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			writeProblem(w, http.StatusBadRequest, "invalid body", "invalid JSON body")
			return
		}
		if strings.TrimSpace(body.Content) == "" {
			writeProblem(w, http.StatusBadRequest, "invalid body", "content must not be empty")
			return
		}
		if current.Message.Role != "user" && current.Message.Role != "assistant" {
			writeProblem(w, http.StatusBadRequest, "invalid message", "only user and assistant messages can be edited")
			return
		}
		if len(current.Message.ToolCalls) > 0 {
			writeProblem(w, http.StatusBadRequest, "invalid message", "messages carrying tool calls cannot be edited")
			return
		}
		if err := s.st.UpdateMessageContent(r.Context(), id, seq, body.Content); err != nil {
			if errors.Is(err, session.ErrMessageNotFound) {
				writeProblem(w, http.StatusNotFound, "not found", "no such message")
				return
			}
			writeProblem(w, http.StatusInternalServerError, "update failed", err.Error())
			return
		}
		w.Header().Set("ETag", `"`+hashToken(body.Content)+`"`)
		writeJSON(w, http.StatusOK, map[string]any{"seq": seq})
	default:
		writeProblem(w, http.StatusMethodNotAllowed, "method not allowed", "use GET, PATCH or PUT")
	}
}

// usageFields renders the shared usage/cost fields. Callers add the legacy
// session/global keys they own.
func usageFields(report usagepkg.Report) map[string]any {
	out := map[string]any{
		"input_tokens":    report.InputTokens,
		"output_tokens":   report.OutputTokens,
		"totalIn":         report.InputTokens,
		"totalOut":        report.OutputTokens,
		"unknown":         report.Unknown,
		"runs":            report.Runs,
		"cost":            report.Cost,
		"pricing_source":  report.PricingSource,
		"unknown_pricing": report.UnknownPricing,
		"models":          report.Models,
		"since":           report.Since,
		"until":           report.Until,
	}
	if report.PricingError != "" {
		out["pricing_error"] = report.PricingError
	}
	return out
}

// collectUsage builds a usage report for a session (empty = all sessions) and
// an optional lower bound in unix millis.
func (s *server) collectUsage(r *http.Request, sessionID string, since int64) (usagepkg.Report, error) {
	options := usagepkg.Options{
		SessionID: sessionID,
		Since:     since,
		Now:       time.Now(),
	}
	if info, authenticated := authFrom(r.Context()); authenticated && !info.scopes["admin"] {
		options.Subject = info.subject
		options.SubjectScoped = true
	}
	return usagepkg.Collect(r.Context(), s.st, options)
}

// collectDailyUsage builds the per-day usage report with the same subject
// scoping as collectUsage.
func (s *server) collectDailyUsage(r *http.Request, days int) (usagepkg.DailyReport, error) {
	options := usagepkg.Options{Now: time.Now()}
	if info, authenticated := authFrom(r.Context()); authenticated && !info.scopes["admin"] {
		options.Subject = info.subject
		options.SubjectScoped = true
	}
	return usagepkg.CollectDaily(r.Context(), s.st, options, days, time.Now())
}

// handleSessionUsage returns a session's token totals. cost is null and
// pricing_source explains why when the model has no configured price; the
// legacy tokensIn/tokensOut keys are preserved for compatibility.
func (s *server) handleSessionUsage(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeProblem(w, http.StatusMethodNotAllowed, "method not allowed", "use GET")
		return
	}
	id := r.PathValue("id")
	report, err := s.collectUsage(r, id, 0)
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "usage failed", err.Error())
		return
	}
	out := usageFields(report)
	out["session"] = id
	out["tokensIn"] = report.InputTokens
	out["tokensOut"] = report.OutputTokens
	writeJSON(w, http.StatusOK, out)
}

// handleSearch searches session messages and returns matching hits.
// handleTemplates lists task-template names in the workspace.
// handleTemplate returns one task-template body.
func (s *server) handleTemplate(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeProblem(w, http.StatusMethodNotAllowed, "method not allowed", "use GET")
		return
	}
	root := workspaceRoot(r)
	if !s.requireWorkspaceSession(w, r, root, r.URL.Query().Get("sessionID")) {
		return
	}
	name := r.PathValue("name")
	body, err := tasktpl.Load(root, name)
	if err != nil {
		writeProblem(w, http.StatusNotFound, "not found", err.Error())
		return
	}
	if !s.authorizeBackupRead(w, r, []byte(body)) {
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"name": name, "body": body})
}

// handleWorkflows lists workflow names in the workspace.
// handleWorkflow returns one workflow definition.
type updatesResponse struct {
	Current    string          `json:"current"`
	APIVersion string          `json:"apiVersion"`
	Notes      []release.Entry `json:"notes"`
}

// handleUpdates returns the running version and release notes parsed from a
// changelog (CHANGELOG.md by default, or ?path=). A missing file yields empty
// notes rather than an error.
func (s *server) handleUpdates(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeProblem(w, http.StatusMethodNotAllowed, "method not allowed", "use GET")
		return
	}
	path := strings.TrimSpace(r.URL.Query().Get("path"))
	if path == "" {
		path = "CHANGELOG.md"
	}
	notes := []release.Entry{}
	if content, err := os.ReadFile(path); err == nil {
		if !s.authorizeBackupRead(w, r, content) {
			return
		}
		if entries, perr := release.ParseChangelog(bytes.NewReader(content)); perr == nil {
			notes = entries
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"current": buildinfo.Version, "apiVersion": apiVersion, "notes": notes})
}

// handleMigrations reports applied schema migration versions.
func (s *server) handleMigrations(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeProblem(w, http.StatusMethodNotAllowed, "method not allowed", "use GET")
		return
	}
	rows, err := s.st.DB().QueryContext(r.Context(), `SELECT version FROM schema_migrations ORDER BY version`)
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "migrations unavailable", err.Error())
		return
	}
	defer rows.Close()
	versions := []int{}
	for rows.Next() {
		var v int
		if err := rows.Scan(&v); err != nil {
			writeProblem(w, http.StatusInternalServerError, "read failed", err.Error())
			return
		}
		versions = append(versions, v)
	}
	writeJSON(w, http.StatusOK, map[string]any{"applied": versions})
}

// handleMigrateApply runs the manual (destructive/opt-in) migrations. It
// requires {"confirm":true}, takes a VACUUM INTO backup and verifies it (mode=ro)
// before applying  Enever auto-dropping without a verified backup.
func (s *server) handleMigrateApply(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeProblem(w, http.StatusMethodNotAllowed, "method not allowed", "use POST")
		return
	}
	if !s.requireAdmin(w, r) {
		return
	}
	if !requireIdempotencyKey(w, r) {
		return
	}
	var body struct {
		Confirm bool `json:"confirm"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeProblem(w, http.StatusBadRequest, "invalid body", "invalid JSON body")
		return
	}
	if !body.Confirm {
		writeProblem(w, http.StatusBadRequest, "confirmation required", `set {"confirm":true} to run manual migrations`)
		return
	}
	base, err := session.DefaultPath()
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "apply failed", err.Error())
		return
	}
	backup := base + ".pre-apply.bak"
	if err := s.st.Backup(r.Context(), backup); err != nil {
		writeProblem(w, http.StatusInternalServerError, "backup failed", err.Error())
		return
	}
	if err := session.VerifySQLite(backup); err != nil {
		writeProblem(w, http.StatusInternalServerError, "backup verification failed (not applying)", err.Error())
		return
	}
	if err := session.ApplyManualMigrations(r.Context(), s.st.DB()); err != nil {
		writeProblem(w, http.StatusInternalServerError, "apply failed", err.Error())
		return
	}
	if err := run.ApplyManualMigrations(r.Context(), s.st.DB()); err != nil {
		writeProblem(w, http.StatusInternalServerError, "apply failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"applied": true, "backup": backup})
}

// handleSupport returns a diagnostics bundle (versions, redacted settings,
// storage stats, checks) for support reports. Secrets are omitted.
// handleDoctor runs read-only environment checks.
func errString(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

func (s *server) handleRestore(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeProblem(w, http.StatusMethodNotAllowed, "method not allowed", "use POST")
		return
	}
	if !requireIdempotencyKey(w, r) {
		return
	}
	if !s.requireAdmin(w, r) {
		return
	}
	mediaType, _, mediaErr := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if mediaErr != nil || (mediaType != "application/vnd.sqlite3" && mediaType != "application/json") {
		writeProblem(w, http.StatusUnsupportedMediaType, "unsupported restore format", "upload a SQLite backup or provide the legacy JSON path request")
		return
	}
	if mediaType == "application/vnd.sqlite3" {
		query := r.URL.Query()
		if len(query) != 2 || len(query["dest"]) != 1 || len(query["confirm"]) != 1 {
			writeProblem(w, http.StatusBadRequest, "invalid restore destination", "provide one relative dest and confirm=true query parameter")
			return
		}
		dest := strings.TrimSpace(query.Get("dest"))
		if dest == "" {
			writeProblem(w, http.StatusBadRequest, "invalid dest", "dest is required")
			return
		}
		if query.Get("confirm") != "true" {
			writeProblem(w, http.StatusBadRequest, "confirmation required", "set confirm=true to restore into a separate database")
			return
		}
		root, err := os.Getwd()
		if err != nil {
			writeProblem(w, http.StatusInternalServerError, "restore unavailable", err.Error())
			return
		}
		destFull, ok := safeWorkspacePath(root, dest, false)
		if !ok {
			writeProblem(w, http.StatusBadRequest, "invalid dest", "dest must stay within the working directory")
			return
		}
		if live, err := session.DefaultPath(); err == nil && sameFile(live, destFull) {
			writeProblem(w, http.StatusBadRequest, "refusing to overwrite the live database", "choose a different dest")
			return
		}
		if r.ContentLength > maxBackupUploadBytes {
			writeProblem(w, http.StatusRequestEntityTooLarge, "backup too large", "uploaded backups are limited to 2 GiB")
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, maxBackupUploadBytes)
		f, err := os.CreateTemp(filepath.Dir(destFull), ".createcode-restore-*.tmp")
		if err != nil {
			writeProblem(w, http.StatusInternalServerError, "restore failed", "the destination directory must already exist and be writable")
			return
		}
		tmpPath := f.Name()
		defer os.Remove(tmpPath)
		digest := sha256.New()
		bytesWritten, err := io.Copy(io.MultiWriter(f, digest), r.Body)
		if err != nil {
			_ = f.Close()
			var tooLarge *http.MaxBytesError
			if errors.As(err, &tooLarge) {
				writeProblem(w, http.StatusRequestEntityTooLarge, "backup too large", "uploaded backups are limited to 2 GiB")
				return
			}
			writeProblem(w, http.StatusBadRequest, "backup upload interrupted", "the selected backup could not be read completely")
			return
		}
		if bytesWritten == 0 {
			_ = f.Close()
			writeProblem(w, http.StatusBadRequest, "empty backup", "select a SQLite backup file")
			return
		}
		if err := f.Sync(); err != nil {
			_ = f.Close()
			writeProblem(w, http.StatusInternalServerError, "restore failed", "the staged backup could not be synchronized")
			return
		}
		if err := f.Close(); err != nil {
			writeProblem(w, http.StatusInternalServerError, "restore failed", "the staged backup could not be closed")
			return
		}
		if err := session.VerifySQLite(tmpPath); err != nil {
			writeProblem(w, http.StatusUnprocessableEntity, "invalid SQLite backup", "the selected file failed SQLite integrity verification")
			return
		}
		if err := os.Link(tmpPath, destFull); err != nil {
			if errors.Is(err, os.ErrExist) {
				writeProblem(w, http.StatusConflict, "restore destination exists", "choose a new destination; existing files are never overwritten")
				return
			}
			writeProblem(w, http.StatusInternalServerError, "restore failed", "the verified backup could not be published at the destination")
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"restored": dest, "bytes": bytesWritten, "sha256": hex.EncodeToString(digest.Sum(nil))})
		return
	}
	var body struct {
		Path    string `json:"path"`
		Dest    string `json:"dest"`
		Confirm bool   `json:"confirm"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeProblem(w, http.StatusBadRequest, "invalid body", "invalid JSON body")
		return
	}
	src := strings.TrimSpace(body.Path)
	dest := strings.TrimSpace(body.Dest)
	if src == "" || dest == "" {
		writeProblem(w, http.StatusBadRequest, "invalid body", "path and dest are required")
		return
	}
	if !body.Confirm {
		writeProblem(w, http.StatusBadRequest, "confirmation required", `set {"confirm":true} to restore`)
		return
	}
	root, err := os.Getwd()
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "restore unavailable", err.Error())
		return
	}
	srcFull, ok := safeWorkspacePath(root, src, true)
	if !ok {
		writeProblem(w, http.StatusBadRequest, "invalid path", "path must be a relative path inside the workspace")
		return
	}
	destFull, ok := safeWorkspacePath(root, dest, false)
	if !ok {
		writeProblem(w, http.StatusBadRequest, "invalid dest", "dest must be a relative path inside the workspace")
		return
	}
	if live, err := session.DefaultPath(); err == nil && sameFile(live, destFull) {
		writeProblem(w, http.StatusBadRequest, "refusing to overwrite the live database", "choose a different dest")
		return
	}
	if err := session.VerifySQLite(srcFull); err != nil {
		writeProblem(w, http.StatusBadRequest, "invalid backup", err.Error())
		return
	}
	if err := copyFile(srcFull, destFull); err != nil {
		if errors.Is(err, os.ErrExist) {
			writeProblem(w, http.StatusConflict, "restore destination exists", "choose a new destination; existing files are never overwritten")
			return
		}
		writeProblem(w, http.StatusInternalServerError, "restore failed", err.Error())
		return
	}
	if err := session.VerifySQLite(destFull); err != nil {
		writeProblem(w, http.StatusInternalServerError, "restored file invalid", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"restored": dest})
}

// sameFile reports whether two paths denote the same file, resolving symlinks
// so a symlink pointing at the live database cannot bypass the guard.
func sameFile(a, b string) bool {
	aa, err1 := filepath.Abs(a)
	bb, err2 := filepath.Abs(b)
	if err1 != nil || err2 != nil {
		return false
	}
	if ra, err := filepath.EvalSymlinks(aa); err == nil {
		aa = ra
	}
	if rb, err := filepath.EvalSymlinks(bb); err == nil {
		bb = rb
	}
	return filepath.Clean(aa) == filepath.Clean(bb)
}

func copyFile(src, dest string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.CreateTemp(filepath.Dir(dest), ".createcode-restore-*.tmp")
	if err != nil {
		return err
	}
	tmpPath := out.Name()
	defer os.Remove(tmpPath)
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		return err
	}
	if err := out.Sync(); err != nil {
		_ = out.Close()
		return err
	}
	if err := out.Close(); err != nil {
		return err
	}
	// Linking publishes the fully written file atomically and fails if dest
	// already exists, so a restore can never truncate an unrelated file.
	return os.Link(tmpPath, dest)
}

// handleReady reports readiness: the database must answer a ping.
func (s *server) handleReady(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeProblem(w, http.StatusMethodNotAllowed, "method not allowed", "use GET")
		return
	}
	if err := s.st.DB().PingContext(r.Context()); err != nil {
		writeProblem(w, http.StatusServiceUnavailable, "not ready", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ready": true, "db": "ok"})
}

// handleBackup writes a consistent copy of the database (VACUUM INTO) to the
// requested path, or a default sibling of the live database.
// handleUsage returns aggregate token usage across sessions plus per-session
// totals.
// handleStorage returns the storage usage snapshot.
// handleGitHubIssueView returns one issue (GET).
func (s *server) handleGitHubIssueView(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeProblem(w, http.StatusMethodNotAllowed, "method not allowed", "use GET")
		return
	}
	number, err := strconv.Atoi(r.URL.Query().Get("number"))
	if err != nil || number <= 0 {
		writeProblem(w, http.StatusBadRequest, "invalid number", "number query parameter required")
		return
	}
	issue, err := github.IssueView(r.Context(), s.gh, workspaceRoot(r), r.URL.Query().Get("repo"), number)
	if err != nil {
		writeProblem(w, http.StatusBadGateway, "github issue failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, issue)
}

// handleGitHubPR views (GET ?number=) or creates (POST) a pull request.
func (s *server) handleGitHubPR(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		number, err := strconv.Atoi(r.URL.Query().Get("number"))
		if err != nil || number <= 0 {
			writeProblem(w, http.StatusBadRequest, "invalid number", "number query parameter required")
			return
		}
		pr, err := github.PRView(r.Context(), s.gh, workspaceRoot(r), r.URL.Query().Get("repo"), number)
		if err != nil {
			writeProblem(w, http.StatusBadGateway, "github pr failed", err.Error())
			return
		}
		writeJSON(w, http.StatusOK, pr)
	case http.MethodPost:
		if !requireIdempotencyKey(w, r) {
			return
		}
		var body struct {
			Cwd   string `json:"cwd"`
			Title string `json:"title"`
			BodyR string `json:"body"`
			Base  string `json:"base"`
			Head  string `json:"head"`
			Repo  string `json:"repo"`
			Draft bool   `json:"draft"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			writeProblem(w, http.StatusBadRequest, "invalid body", "invalid JSON body")
			return
		}
		if strings.TrimSpace(body.Title) == "" {
			writeProblem(w, http.StatusBadRequest, "invalid body", "title is required")
			return
		}
		root := strings.TrimSpace(body.Cwd)
		if root == "" {
			root = workspaceRoot(r)
		}
		url, err := github.CreatePR(r.Context(), s.gh, root, github.CreatePROptions{
			Title: body.Title, Body: body.BodyR, Base: body.Base, Head: body.Head, Repo: body.Repo, Draft: body.Draft,
		})
		if err != nil {
			writeProblem(w, http.StatusBadGateway, "create pr failed", err.Error())
			return
		}
		writeJSON(w, http.StatusCreated, map[string]string{"url": url})
	default:
		writeProblem(w, http.StatusMethodNotAllowed, "method not allowed", "use GET or POST")
	}
}

// handleGitHubPRDiff returns a pull request's diff.
func (s *server) handleGitHubPRDiff(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeProblem(w, http.StatusMethodNotAllowed, "method not allowed", "use GET")
		return
	}
	if !s.requireAdmin(w, r) {
		return
	}
	number, err := strconv.Atoi(r.URL.Query().Get("number"))
	if err != nil || number <= 0 {
		writeProblem(w, http.StatusBadRequest, "invalid number", "number query parameter required")
		return
	}
	diff, err := github.PRDiff(r.Context(), s.gh, workspaceRoot(r), r.URL.Query().Get("repo"), number)
	if err != nil {
		writeProblem(w, http.StatusBadGateway, "github pr diff failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"diff": diff})
}

// handleGitHubReviewPrompt builds a review prompt from a PR's detail and diff.
func (s *server) handleGitHubReviewPrompt(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeProblem(w, http.StatusMethodNotAllowed, "method not allowed", "use GET")
		return
	}
	if !s.requireAdmin(w, r) {
		return
	}
	number, err := strconv.Atoi(r.URL.Query().Get("number"))
	if err != nil || number <= 0 {
		writeProblem(w, http.StatusBadRequest, "invalid number", "number query parameter required")
		return
	}
	root := workspaceRoot(r)
	repo := r.URL.Query().Get("repo")
	detail, err := github.PRView(r.Context(), s.gh, root, repo, number)
	if err != nil {
		writeProblem(w, http.StatusBadGateway, "github pr failed", err.Error())
		return
	}
	diff, err := github.PRDiff(r.Context(), s.gh, root, repo, number)
	if err != nil {
		writeProblem(w, http.StatusBadGateway, "github pr diff failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"prompt": github.ReviewPrompt(detail, diff)})
}

// handleGitHubFixPrompt builds a fix prompt from a PR's detail and review comments.
func (s *server) handleGitHubFixPrompt(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeProblem(w, http.StatusMethodNotAllowed, "method not allowed", "use GET")
		return
	}
	number, err := strconv.Atoi(r.URL.Query().Get("number"))
	if err != nil || number <= 0 {
		writeProblem(w, http.StatusBadRequest, "invalid number", "number query parameter required")
		return
	}
	root := workspaceRoot(r)
	repo := r.URL.Query().Get("repo")
	detail, err := github.PRView(r.Context(), s.gh, root, repo, number)
	if err != nil {
		writeProblem(w, http.StatusBadGateway, "github pr failed", err.Error())
		return
	}
	comments, err := github.ReviewComments(r.Context(), s.gh, root, repo, number)
	if err != nil {
		writeProblem(w, http.StatusBadGateway, "github pr comments failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"prompt": github.FixPrompt(detail, comments)})
}

// handleGitHubPRComments returns a pull request's review comments.
func (s *server) handleGitHubPRComments(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeProblem(w, http.StatusMethodNotAllowed, "method not allowed", "use GET")
		return
	}
	number, err := strconv.Atoi(r.URL.Query().Get("number"))
	if err != nil || number <= 0 {
		writeProblem(w, http.StatusBadRequest, "invalid number", "number query parameter required")
		return
	}
	items, err := github.ReviewComments(r.Context(), s.gh, workspaceRoot(r), r.URL.Query().Get("repo"), number)
	if err != nil {
		writeProblem(w, http.StatusBadGateway, "github pr comments failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

// handleGitHubBranch returns the current git branch of the workspace.
func (s *server) handleGitHubBranch(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeProblem(w, http.StatusMethodNotAllowed, "method not allowed", "use GET")
		return
	}
	branch, err := github.CurrentBranch(r.Context(), s.gh, workspaceRoot(r))
	if err != nil {
		writeProblem(w, http.StatusBadGateway, "github branch failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"branch": branch})
}

// handleGitHubRuns lists GitHub Actions runs via the gh runner.
func (s *server) handleGitHubRuns(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeProblem(w, http.StatusMethodNotAllowed, "method not allowed", "use GET")
		return
	}
	items, err := github.Runs(r.Context(), s.gh, workspaceRoot(r),
		r.URL.Query().Get("repo"), r.URL.Query().Get("branch"), parseLimit(r.URL.Query().Get("limit"), 5, 50))
	if err != nil {
		writeProblem(w, http.StatusBadGateway, "github runs failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

// handleGitHubPRs lists GitHub pull requests via the gh runner.
func (s *server) handleGitHubPRs(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeProblem(w, http.StatusMethodNotAllowed, "method not allowed", "use GET")
		return
	}
	if r.URL.Query().Get("history") == "1" {
		root := strings.TrimSpace(r.URL.Query().Get("cwd"))
		if root == "" {
			writeProblem(w, http.StatusBadRequest, "workspace required", "select a project or session workspace")
			return
		}
		if !s.requireWorkspaceSession(w, r, root, r.URL.Query().Get("sessionID")) {
			return
		}
		remote, failed := runGit(root, "remote", "get-url", "origin")
		if failed {
			writeProblem(w, http.StatusBadRequest, "no GitHub origin", strings.TrimSpace(remote))
			return
		}
		repo, ok := github.RepositoryFromRemote(strings.TrimSpace(remote))
		if !ok {
			writeProblem(w, http.StatusBadRequest, "invalid GitHub origin", "origin must identify a GitHub owner/repository")
			return
		}
		if requested := strings.TrimSpace(r.URL.Query().Get("repo")); requested != "" && !strings.EqualFold(requested, repo) {
			writeProblem(w, http.StatusBadRequest, "repository mismatch", "history is limited to the selected workspace origin")
			return
		}
		limit := parseLimit(r.URL.Query().Get("limit"), 100, 100)
		result, err := github.PRHistoryList(r.Context(), s.gh, root, repo, limit)
		if err != nil {
			writeProblem(w, http.StatusBadGateway, "github pull request history failed", err.Error())
			return
		}
		writeJSON(w, http.StatusOK, result)
		return
	}
	items, err := github.PRList(r.Context(), s.gh, workspaceRoot(r),
		r.URL.Query().Get("repo"), r.URL.Query().Get("state"), parseLimit(r.URL.Query().Get("limit"), 20, 100))
	if err != nil {
		writeProblem(w, http.StatusBadGateway, "github prs failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

// handleGitHubReleases lists a bounded window of published releases for the
// explicitly selected workspace's origin repository. It is read-only.
func (s *server) handleGitHubReleases(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeProblem(w, http.StatusMethodNotAllowed, "method not allowed", "use GET")
		return
	}
	root := strings.TrimSpace(r.URL.Query().Get("cwd"))
	if root == "" {
		writeProblem(w, http.StatusBadRequest, "workspace required", "select a project or session workspace")
		return
	}
	if !s.requireWorkspaceSession(w, r, root, r.URL.Query().Get("sessionID")) {
		return
	}
	remote, failed := runGit(root, "remote", "get-url", "origin")
	if failed {
		writeProblem(w, http.StatusBadRequest, "no GitHub origin", strings.TrimSpace(remote))
		return
	}
	repo, ok := github.RepositoryFromRemote(strings.TrimSpace(remote))
	if !ok {
		writeProblem(w, http.StatusBadRequest, "invalid GitHub origin", "origin must identify a GitHub owner/repository")
		return
	}
	if tags := r.URL.Query()["tag"]; len(tags) > 0 {
		if err := github.ValidateReleaseTags(tags); err != nil {
			writeProblem(w, http.StatusBadRequest, "invalid release selection", err.Error())
			return
		}
		items, err := github.ReleaseNotes(r.Context(), s.gh, root, repo, tags)
		if err != nil {
			writeProblem(w, http.StatusBadGateway, "github release notes failed", err.Error())
			return
		}
		writeJSON(w, http.StatusOK, github.ReleaseListResponse{Repo: repo, Items: items, Limit: len(tags)})
		return
	}
	limit := parseLimit(r.URL.Query().Get("limit"), 100, 100)
	items, truncated, err := github.ReleaseList(r.Context(), s.gh, root, repo, limit)
	if err != nil {
		writeProblem(w, http.StatusBadGateway, "github releases failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, github.ReleaseListResponse{Repo: repo, Items: items, Limit: limit, Truncated: truncated})
}

// handleGitHub returns the repository context (owner/repo, remote, branch)
// derived from local git config  Eit does not contact GitHub.
func (s *server) handleGitHub(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeProblem(w, http.StatusMethodNotAllowed, "method not allowed", "use GET")
		return
	}
	root := workspaceRoot(r)
	remote, remoteErr := runGit(root, "remote", "get-url", "origin")
	if remoteErr {
		writeProblem(w, http.StatusBadRequest, "no origin remote", strings.TrimSpace(remote))
		return
	}
	branch, _ := runGit(root, "rev-parse", "--abbrev-ref", "HEAD")
	out := map[string]string{
		"remote": strings.TrimSpace(remote),
		"branch": strings.TrimSpace(branch),
		"repo":   parseRepo(strings.TrimSpace(remote)),
	}
	writeJSON(w, http.StatusOK, out)
}

// parseRepo extracts "owner/repo" from https or ssh git remotes.
func parseRepo(remote string) string {
	remote = strings.TrimSuffix(remote, ".git")
	if i := strings.Index(remote, "://"); i >= 0 {
		rest := remote[i+3:]
		if j := strings.Index(rest, "/"); j >= 0 {
			return rest[j+1:]
		}
		return ""
	}
	if i := strings.Index(remote, ":"); i >= 0 { // git@host:owner/repo
		return remote[i+1:]
	}
	return remote
}

// handleTerminal runs a command and streams its output as SSE lines, ending
// with an "exit" event carrying whether it failed.
func (s *server) handleTerminal(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeProblem(w, http.StatusMethodNotAllowed, "method not allowed", "use POST")
		return
	}
	if !s.requireAdmin(w, r) {
		return
	}
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeProblem(w, http.StatusInternalServerError, "streaming unsupported", "server cannot stream")
		return
	}
	var body struct {
		Cwd     string `json:"cwd"`
		Command string `json:"command"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeProblem(w, http.StatusBadRequest, "invalid body", "invalid JSON body")
		return
	}
	if strings.TrimSpace(body.Command) == "" {
		writeProblem(w, http.StatusBadRequest, "invalid body", "command is required")
		return
	}
	root := strings.TrimSpace(body.Cwd)
	if root == "" {
		root = workspaceRoot(r)
	}
	shell, flag := shellCommand()
	cmd := exec.CommandContext(r.Context(), shell, flag, body.Command)
	cmd.Dir = root
	out, err := cmd.CombinedOutput()

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.WriteHeader(http.StatusOK)
	for _, line := range strings.Split(string(out), "\n") {
		fmt.Fprintf(w, "data: %s\n\n", line)
	}
	fmt.Fprintf(w, "event: exit\ndata: {\"isError\":%t}\n\n", err != nil)
	flusher.Flush()
}

// shellCommand returns the OS shell and its command flag.
func shellCommand() (string, string) {
	if runtime.GOOS == "windows" {
		return "cmd", "/c"
	}
	return "sh", "-c"
}

// quoteShellArg renders v as a single literal argument for the OS shell so a
// caller-supplied value cannot break out into a second command. On Windows the
// value is double-quoted (cmd treats & | < > ( ) ^ as literals inside quotes)
// and characters that would still escape or expand are rejected; on POSIX the
// value is single-quoted.
func quoteShellArg(v string) (string, bool) {
	if strings.ContainsAny(v, "\x00\r\n") {
		return "", false
	}
	if runtime.GOOS == "windows" {
		if strings.ContainsAny(v, "\"%") {
			return "", false
		}
		return `"` + v + `"`, true
	}
	return "'" + strings.ReplaceAll(v, "'", `'\''`) + "'", true
}

// handleVerify runs a verification command in the workspace and returns its
// output and whether it exited non-zero.
func (s *server) handleVerify(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeProblem(w, http.StatusMethodNotAllowed, "method not allowed", "use POST")
		return
	}
	if !s.requireAdmin(w, r) {
		return
	}
	var body struct {
		Cwd     string `json:"cwd"`
		Command string `json:"command"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeProblem(w, http.StatusBadRequest, "invalid body", "invalid JSON body")
		return
	}
	if strings.TrimSpace(body.Command) == "" {
		writeProblem(w, http.StatusBadRequest, "invalid body", "command is required")
		return
	}
	root := strings.TrimSpace(body.Cwd)
	if root == "" {
		root = workspaceRoot(r)
	}
	res, err := tool.RunShell(r.Context(), root, body.Command)
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "verify failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"isError": res.IsError, "output": res.Output})
}

// handleSessionChanges lists the files a session changed (from checkpoints).
func (s *server) handleSessionChanges(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeProblem(w, http.StatusMethodNotAllowed, "method not allowed", "use GET")
		return
	}
	cp, err := checkpoint.New(s.st.DB())
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "changes unavailable", err.Error())
		return
	}
	entries, err := cp.Original(r.Context(), r.PathValue("id"))
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "list failed", err.Error())
		return
	}
	paths := make([]string, 0, len(entries))
	for _, e := range entries {
		paths = append(paths, e.Path)
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": paths})
}

func (s *server) resolveCheckpointRoot(w http.ResponseWriter, r *http.Request, sessionID, sessionRoot, requestedRoot string) (string, bool) {
	sessionRoot = strings.TrimSpace(sessionRoot)
	requestedRoot = strings.TrimSpace(requestedRoot)
	isTemporary, err := s.st.IsTemporarySession(r.Context(), sessionID)
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "workspace unavailable", "temporary workspace ownership could not be checked")
		return "", false
	}
	if isTemporary {
		root := requestedRoot
		if root == "" {
			root = sessionRoot
		}
		if root == "" {
			writeProblem(w, http.StatusConflict, "workspace unavailable", "the temporary session has no assigned workspace")
			return "", false
		}
		isAssignedRoot, err := s.st.IsTemporaryWorkspaceRoot(r.Context(), sessionID, root)
		if err != nil {
			writeProblem(w, http.StatusInternalServerError, "workspace unavailable", "temporary workspace ownership could not be checked")
			return "", false
		}
		if !isAssignedRoot {
			writeProblem(w, http.StatusConflict, "workspace session mismatch", "a temporary session can only use its assigned workspace")
			return "", false
		}
		return root, true
	}
	if sessionRoot == "" {
		writeProblem(w, http.StatusConflict, "workspace unavailable", "the session has no recorded workspace; refusing to restore files to an unverified path")
		return "", false
	}
	if requestedRoot != "" && !sameWorkspacePath(requestedRoot, sessionRoot) {
		writeProblem(w, http.StatusConflict, "workspace session mismatch", "a session can only use its recorded workspace")
		return "", false
	}
	return sessionRoot, true
}

// handleCheckpoints previews a session's saved files for a guarded restore.
func (s *server) handleCheckpoints(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeProblem(w, http.StatusMethodNotAllowed, "method not allowed", "use GET")
		return
	}
	sessionID := r.PathValue("id")
	sess, err := s.st.GetSession(r.Context(), sessionID)
	if err != nil {
		writeProblem(w, http.StatusNotFound, "not found", "no session "+sessionID)
		return
	}
	root, ok := s.resolveCheckpointRoot(w, r, sessionID, sess.CWD, r.URL.Query().Get("cwd"))
	if !ok {
		return
	}
	cp, err := checkpoint.New(s.st.DB())
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "checkpoints unavailable", err.Error())
		return
	}
	entries, err := cp.Original(r.Context(), sessionID)
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "list failed", err.Error())
		return
	}
	if err := checkpoint.ValidateWorkspaceRoot(root, sess.CWD, entries); err != nil {
		writeProblem(w, http.StatusConflict, "workspace changed", "the checkpoint workspace identity could not be verified; no files were changed")
		return
	}
	revision, changes, err := checkpoint.Preview(root, sessionID, entries)
	if err != nil {
		writeProblem(w, http.StatusConflict, "workspace unavailable", "checkpointed files could not be reviewed safely")
		return
	}
	changeByPath := make(map[string]string, len(changes))
	for _, change := range changes {
		changeByPath[change.Path] = change.Action
	}
	type item struct {
		Path    string `json:"path"`
		Existed bool   `json:"existed"`
		Action  string `json:"action"`
	}
	items := make([]item, 0, len(entries))
	for _, e := range entries {
		items = append(items, item{Path: e.Path, Existed: e.Existed, Action: changeByPath[e.Path]})
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "revision": revision})
}

// handleRevert restores a session's pre-session file state under cwd.
func (s *server) handleRevert(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeProblem(w, http.StatusMethodNotAllowed, "method not allowed", "use POST")
		return
	}
	var body struct {
		Cwd              string   `json:"cwd"`
		ExpectedRevision string   `json:"expectedRevision"`
		SelectedPaths    []string `json:"selectedPaths"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	sessionID := r.PathValue("id")
	sess, err := s.st.GetSession(r.Context(), sessionID)
	if err != nil {
		writeProblem(w, http.StatusNotFound, "not found", "no session "+sessionID)
		return
	}
	requestedRoot := strings.TrimSpace(body.Cwd)
	if requestedRoot == "" {
		requestedRoot = strings.TrimSpace(r.URL.Query().Get("cwd"))
	}
	root, ok := s.resolveCheckpointRoot(w, r, sessionID, sess.CWD, requestedRoot)
	if !ok {
		return
	}
	unlockWorkspace, lockErr := s.lockPromptWorkspace(r.Context(), sessionID, root)
	if lockErr != nil {
		writeProblem(w, http.StatusConflict, "workspace unavailable", "the session workspace could not be locked for restore")
		return
	}
	defer unlockWorkspace()
	releaseRun, runOK := s.lockSessionRun(sessionID)
	if !runOK {
		writeProblem(w, http.StatusConflict, "run active", "files cannot be restored while this session is running")
		return
	}
	defer releaseRun()
	if s.live != nil {
		for _, activeSession := range s.live.Active() {
			if activeSession == sessionID {
				writeProblem(w, http.StatusConflict, "run active", "files cannot be restored while this session is running")
				return
			}
		}
	}
	if strings.TrimSpace(body.ExpectedRevision) == "" {
		writeProblem(w, http.StatusBadRequest, "restore preview required", "expectedRevision from the latest checkpoint preview is required")
		return
	}
	cp, err := checkpoint.New(s.st.DB())
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "checkpoints unavailable", err.Error())
		return
	}
	entries, err := cp.Original(r.Context(), r.PathValue("id"))
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "load failed", err.Error())
		return
	}
	if err := checkpoint.ValidateWorkspaceRoot(root, sess.CWD, entries); err != nil {
		writeProblem(w, http.StatusConflict, "workspace changed", "the checkpoint workspace identity could not be verified; no files were changed")
		return
	}
	currentRevision, changes, err := checkpoint.Preview(root, sessionID, entries)
	if err != nil {
		writeProblem(w, http.StatusConflict, "workspace unavailable", "checkpointed files could not be reviewed safely")
		return
	}
	if body.ExpectedRevision != currentRevision {
		writeProblem(w, http.StatusConflict, "workspace changed", "the workspace changed after the restore preview; review it again before restoring")
		return
	}
	if len(changes) == 0 {
		writeJSON(w, http.StatusOK, map[string]int{"restored": 0, "deleted": 0})
		return
	}
	changedPaths := make(map[string]struct{}, len(changes))
	for _, change := range changes {
		changedPaths[change.Path] = struct{}{}
	}
	if body.SelectedPaths != nil {
		selected := make(map[string]struct{}, len(body.SelectedPaths))
		for _, path := range body.SelectedPaths {
			if _, changed := changedPaths[path]; !changed {
				writeProblem(w, http.StatusBadRequest, "invalid restore selection", "selectedPaths must contain only files in the latest preview")
				return
			}
			if _, duplicate := selected[path]; duplicate {
				writeProblem(w, http.StatusBadRequest, "invalid restore selection", "selectedPaths must not contain duplicate paths")
				return
			}
			selected[path] = struct{}{}
		}
		if len(selected) == 0 {
			writeProblem(w, http.StatusBadRequest, "invalid restore selection", "select at least one file from the latest preview")
			return
		}
		changedPaths = selected
	}
	changedEntries := make([]checkpoint.Entry, 0, len(changes))
	for _, entry := range entries {
		if _, changed := changedPaths[entry.Path]; changed {
			changedEntries = append(changedEntries, entry)
		}
	}
	restored, deleted, err := checkpoint.Revert(root, changedEntries)
	if err != nil {
		var partial *checkpoint.RevertError
		if errors.As(err, &partial) {
			writeCheckpointRestoreFailure(w, partial)
			return
		}
		writeProblem(w, http.StatusInternalServerError, "revert failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]int{"restored": restored, "deleted": deleted})
}

func writeCheckpointRestoreFailure(w http.ResponseWriter, failure *checkpoint.RevertError) {
	const status = http.StatusInternalServerError
	title := localizedProblemTitle(status, "revert failed")
	detail := fmt.Sprintf("Restore stopped after restoring %d and deleting %d file(s). Review the refreshed preview before trying again.", failure.Restored, failure.Deleted)
	log.Printf("api fault status=%d title=%q requestId=%s detail=%q", status, title, w.Header().Get("X-Request-Id"), failure.Error())
	body := problemBody(w, status, title, detail)
	body["restore"] = map[string]any{
		"restored": failure.Restored,
		"deleted":  failure.Deleted,
	}
	w.Header().Set("Content-Type", "application/problem+json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

// handleSessionCommentDelete removes one diff comment.
func (s *server) handleSessionCommentDelete(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodDelete {
		writeProblem(w, http.StatusMethodNotAllowed, "method not allowed", "use DELETE")
		return
	}
	cid, err := strconv.ParseInt(r.PathValue("cid"), 10, 64)
	if err != nil {
		writeProblem(w, http.StatusBadRequest, "invalid id", "comment id must be an integer")
		return
	}
	if err := s.st.DeleteDiffComment(r.Context(), r.PathValue("id"), cid); err != nil {
		if errors.Is(err, session.ErrMessageNotFound) {
			writeProblem(w, http.StatusNotFound, "not found", "no such comment")
			return
		}
		writeProblem(w, http.StatusInternalServerError, "delete failed", err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// sessionETag is a strong validator over the full session representation
// (including updated_at), so any change produces a new value.
func sessionETag(sess *session.Session) string {
	h := sha256.Sum256([]byte(fmt.Sprintf("%s|%s|%s|%s|%s|%t|%t|%d|%d|%d|%d",
		sess.ID, sess.Title, sess.CWD, sess.Model, sess.Mode, sess.Pinned, sess.Archived,
		sess.TokensIn, sess.TokensOut, sess.CreatedAt, sess.UpdatedAt)))
	return hex.EncodeToString(h[:])
}

// handleRuns lists runs with opaque-cursor pagination: {items, nextCursor}.
func (s *server) handleRuns(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeProblem(w, http.StatusMethodNotAllowed, "method not allowed", "use GET")
		return
	}
	if s.ledger == nil {
		writeProblem(w, http.StatusNotImplemented, "runs unavailable", "no run ledger configured")
		return
	}
	limit := parseLimit(r.URL.Query().Get("limit"), 50, 200)
	offset := decodeCursor(r.URL.Query().Get("cursor"))
	if parent := strings.TrimSpace(r.URL.Query().Get("parent")); parent != "" {
		items, err := s.ledger.ListChildRuns(r.Context(), parent, limit)
		if err != nil {
			writeProblem(w, http.StatusInternalServerError, "list failed", err.Error())
			return
		}
		if info, authenticated := authFrom(r.Context()); authenticated && !info.scopes["admin"] {
			visible := items[:0]
			for _, item := range items {
				allowed, err := s.apiSubjectOwnsTemporarySession(r, item.SessionID)
				if err != nil {
					writeProblem(w, http.StatusInternalServerError, "list failed", "run ownership could not be checked")
					return
				}
				if allowed {
					visible = append(visible, item)
				}
			}
			items = visible
		}
		writeJSON(w, http.StatusOK, pageResponse(items, limit, 0, len(items)))
		return
	}
	var items []run.Run
	var err error
	if info, authenticated := authFrom(r.Context()); authenticated && !info.scopes["admin"] {
		items, err = s.ledger.ListRunsPageForSubject(r.Context(), limit, offset, info.subject)
	} else {
		items, err = s.ledger.ListRunsPage(r.Context(), limit, offset)
	}
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "list failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, pageResponse(items, limit, offset, len(items)))
}

// workspaceRoot resolves the workspace root for a workspace endpoint: the cwd
// query parameter, or the server's working directory.
func workspaceRoot(r *http.Request) string {
	if cwd := strings.TrimSpace(r.URL.Query().Get("cwd")); cwd != "" {
		return cwd
	}
	if wd, err := os.Getwd(); err == nil {
		return wd
	}
	return "."
}

// handleFS reads (GET) or writes (PUT) one workspace file, confined to the
// root. Writes require If-Match (428 missing, 412 mismatch); * forces.
func (s *server) handleFS(w http.ResponseWriter, r *http.Request) {
	root := workspaceRoot(r)
	if !s.requireWorkspaceSession(w, r, root, r.URL.Query().Get("sessionID")) {
		return
	}
	rel := strings.TrimSpace(r.URL.Query().Get("path"))
	_, ok := safeJoin(root, rel)
	if !ok {
		writeProblem(w, http.StatusBadRequest, "invalid path", "path must be a relative path inside the workspace")
		return
	}
	workspace, err := os.OpenRoot(root)
	if err != nil {
		writeProblem(w, http.StatusBadRequest, "workspace unavailable", "workspace directory could not be opened")
		return
	}
	defer workspace.Close()
	switch r.Method {
	case http.MethodGet:
		data, err := workspace.ReadFile(rel)
		if err != nil {
			writeProblem(w, http.StatusNotFound, "not found", "no such file")
			return
		}
		if !s.authorizeBackupRead(w, r, data) {
			return
		}
		w.Header().Set("ETag", `"`+hashToken(string(data))+`"`)
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, _ = w.Write(data)
	case http.MethodPut:
		s.fileMu.Lock()
		defer s.fileMu.Unlock()
		r.Body = http.MaxBytesReader(w, r.Body, 8<<20)
		body, err := io.ReadAll(r.Body)
		if err != nil {
			writeProblem(w, http.StatusBadRequest, "read failed", err.Error())
			return
		}
		im := strings.TrimSpace(r.Header.Get("If-Match"))
		if im == "" {
			writeProblem(w, http.StatusPreconditionRequired, "precondition required", "If-Match is required for writes")
			return
		}
		cur, rerr := workspace.ReadFile(rel)
		if rerr == nil {
			if im != "*" && im != `"`+hashToken(string(cur))+`"` {
				writeProblem(w, http.StatusPreconditionFailed, "precondition failed", "the If-Match validator does not match")
				return
			}
		} else if im != "*" {
			writeProblem(w, http.StatusPreconditionFailed, "precondition failed", "the file does not exist")
			return
		}
		if err := workspace.MkdirAll(filepath.Dir(rel), 0o755); err != nil {
			writeProblem(w, http.StatusInternalServerError, "write failed", err.Error())
			return
		}
		if err := writeWorkspaceFile(workspace, rel, body); err != nil {
			writeProblem(w, http.StatusInternalServerError, "write failed", err.Error())
			return
		}
		w.Header().Set("ETag", `"`+hashToken(string(body))+`"`)
		writeJSON(w, http.StatusOK, map[string]any{"path": rel, "bytes": len(body)})
	default:
		writeProblem(w, http.StatusMethodNotAllowed, "method not allowed", "use GET or PUT")
	}
}

// runGit runs git in cwd (no shell, so arguments cannot inject a command). It
// reports isError=true for a non-zero exit with the combined output.
func runGit(cwd string, args ...string) (string, bool) {
	cmd := exec.Command("git", args...)
	cmd.Dir = cwd
	out, err := cmd.CombinedOutput()
	return string(out), err != nil
}

// handleGitStage stages the given paths (git add -- <paths>).
func (s *server) handleGitStage(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeProblem(w, http.StatusMethodNotAllowed, "method not allowed", "use POST")
		return
	}
	if !requireIdempotencyKey(w, r) {
		return
	}
	var body struct {
		Cwd       string   `json:"cwd"`
		SessionID string   `json:"sessionID"`
		Paths     []string `json:"paths"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeProblem(w, http.StatusBadRequest, "invalid body", "invalid JSON body")
		return
	}
	if len(body.Paths) == 0 {
		writeProblem(w, http.StatusBadRequest, "invalid body", "paths is required")
		return
	}
	for _, p := range body.Paths {
		if strings.TrimSpace(p) == "" || strings.HasPrefix(p, "-") {
			writeProblem(w, http.StatusBadRequest, "invalid path", "paths must be non-empty and not start with '-'")
			return
		}
	}
	root := strings.TrimSpace(body.Cwd)
	if root == "" {
		root = workspaceRoot(r)
	}
	if !s.requireWorkspaceSession(w, r, root, body.SessionID) {
		return
	}
	out, isErr := runGit(root, append([]string{"add", "--"}, body.Paths...)...)
	if isErr {
		writeProblem(w, http.StatusBadRequest, "git add failed", strings.TrimSpace(out))
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"staged": len(body.Paths), "output": out})
}

// handleGitCommit creates a commit with the given message.
func (s *server) handleGitCommit(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeProblem(w, http.StatusMethodNotAllowed, "method not allowed", "use POST")
		return
	}
	if !requireIdempotencyKey(w, r) {
		return
	}
	var body struct {
		Cwd       string `json:"cwd"`
		SessionID string `json:"sessionID"`
		Message   string `json:"message"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeProblem(w, http.StatusBadRequest, "invalid body", "invalid JSON body")
		return
	}
	if strings.TrimSpace(body.Message) == "" {
		writeProblem(w, http.StatusBadRequest, "invalid body", "message is required")
		return
	}
	root := strings.TrimSpace(body.Cwd)
	if root == "" {
		root = workspaceRoot(r)
	}
	if !s.requireWorkspaceSession(w, r, root, body.SessionID) {
		return
	}
	out, isErr := runGit(root, "commit", "-m", body.Message)
	if isErr {
		writeProblem(w, http.StatusBadRequest, "git commit failed", strings.TrimSpace(out))
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"output": out})
}

// safeJoin resolves rel under root, rejecting absolute paths and traversal.
func safeJoin(root, rel string) (string, bool) {
	if rel == "" || filepath.IsAbs(rel) {
		return "", false
	}
	clean := filepath.Clean(rel)
	if clean == "." || clean == ".." || strings.HasPrefix(clean, ".."+string(filepath.Separator)) {
		return "", false
	}
	full := filepath.Join(root, clean)
	back, err := filepath.Rel(root, full)
	if err != nil || back == ".." || strings.HasPrefix(back, ".."+string(filepath.Separator)) {
		return "", false
	}
	return full, true
}

// safeWorkspacePath resolves existing symlinks before a restore reads or
// publishes a file. For a new destination, its parent must already exist and
// resolve inside the workspace; the returned path pins that resolved parent.
func safeWorkspacePath(root, rel string, mustExist bool) (string, bool) {
	full, ok := safeJoin(root, rel)
	if !ok {
		return "", false
	}
	resolvedRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		return "", false
	}
	if resolved, err := filepath.EvalSymlinks(full); err == nil {
		if !pathWithin(resolvedRoot, resolved) {
			return "", false
		}
		if mustExist {
			return resolved, true
		}
		return full, true
	} else if !errors.Is(err, os.ErrNotExist) || mustExist {
		return "", false
	}
	resolvedParent, err := filepath.EvalSymlinks(filepath.Dir(full))
	if err != nil || !pathWithin(resolvedRoot, resolvedParent) {
		return "", false
	}
	candidate := filepath.Join(resolvedParent, filepath.Base(full))
	if !pathWithin(resolvedRoot, candidate) {
		return "", false
	}
	return candidate, true
}

func pathWithin(root, path string) bool {
	rel, err := filepath.Rel(root, path)
	if err != nil {
		return false
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

func writeFileAtomic(path string, data []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".fs-*.tmp")
	if err != nil {
		return err
	}
	name := tmp.Name()
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		os.Remove(name)
		return err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(name)
		return err
	}
	return os.Rename(name, path)
}

// handleWorktree removes a managed worktree.
func (s *server) handleWorktree(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodDelete {
		writeProblem(w, http.StatusMethodNotAllowed, "method not allowed", "use DELETE")
		return
	}
	force := r.URL.Query().Get("force") == "1"
	root := r.URL.Query().Get("cwd")
	if strings.TrimSpace(root) == "" {
		root = workspaceRoot(r)
	}
	if !s.requireWorkspaceSession(w, r, root, r.URL.Query().Get("sessionID")) {
		return
	}
	if err := worktree.Remove(r.Context(), root, r.PathValue("name"), force); err != nil {
		writeProblem(w, http.StatusBadRequest, "remove failed", err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// writeGitFailure keeps raw git output out of problem details; stderr can
// contain absolute paths and credentials embedded in remote URLs.
func writeGitFailure(w http.ResponseWriter, output string) {
	if strings.Contains(strings.ToLower(output), "not a git repository") {
		writeProblem(w, http.StatusBadRequest, "not a git repository", "this workspace is not a git repository")
		return
	}
	writeProblem(w, http.StatusInternalServerError, "git failed", "the git command failed; retry or choose another workspace")
}

// runWorkspaceGitRequest runs a read-only Git command for an HTTP request.
// Disconnects and server shutdown cancel the request context; those are not
// Git failures and must not be reported or logged as 500 responses.
func runWorkspaceGitRequest(w http.ResponseWriter, r *http.Request, root, command string) (tool.Result, bool) {
	if r.Context().Err() != nil {
		return tool.Result{}, false
	}
	res, err := tool.RunShell(r.Context(), root, command)
	if !finishWorkspaceGitRequest(w, r, res, err) {
		return tool.Result{}, false
	}
	return res, true
}

func finishWorkspaceGitRequest(w http.ResponseWriter, r *http.Request, res tool.Result, err error) bool {
	if r.Context().Err() != nil {
		return false
	}
	if err != nil {
		log.Print(workspaceGitInvocationFailureDiagnostic(r, w.Header().Get("X-Request-Id"), err))
		writeProblem(w, http.StatusInternalServerError, "git failed", "the git command could not run; retry or choose another workspace")
		return false
	}
	if res.IsError {
		log.Print(workspaceGitCommandFailureDiagnostic(r, w.Header().Get("X-Request-Id"), res))
		writeGitFailure(w, res.Output)
		return false
	}
	return true
}

func workspaceGitCommandFailureDiagnostic(r *http.Request, requestID string, res tool.Result) string {
	requestID, method, route := workspaceGitDiagnosticRequestFields(r, requestID)
	return fmt.Sprintf("workspace git command failed requestId=%s method=%s route=%s stage=git_exit exitCode=%d", requestID, method, route, res.ExitCode)
}

func workspaceGitInvocationFailureDiagnostic(r *http.Request, requestID string, err error) string {
	requestID, method, route := workspaceGitDiagnosticRequestFields(r, requestID)
	stage := "unknown"
	detail := ""
	var processErr *tool.ShellProcessError
	if errors.As(err, &processErr) {
		switch processErr.Stage {
		case "prepare", "start", "create_job", "configure_job", "create_process", "open_process", "assign_job", "find_thread", "resume_thread":
			stage = processErr.Stage
		}
		var errno syscall.Errno
		if errors.As(processErr.Err, &errno) {
			detail = fmt.Sprintf("osErrno=%d", uint32(errno))
		} else if processErr.Err != nil {
			detail = fmt.Sprintf("causeType=%T", processErr.Err)
		}
	} else if err != nil {
		detail = fmt.Sprintf("causeType=%T", err)
	}
	return strings.TrimSpace(fmt.Sprintf("workspace git invocation failed requestId=%s method=%s route=%s stage=%s %s", requestID, method, route, stage, detail))
}

func workspaceGitDiagnosticRequestFields(r *http.Request, requestID string) (string, string, string) {
	route := "unknown"
	method := "unknown"
	if r != nil {
		switch r.Pattern {
		case "/api/v1/changes":
			route = "changes"
		case "/api/v1/diff":
			route = "diff"
		}
		if r.Method == http.MethodGet || r.Method == http.MethodHead {
			method = r.Method
		}
	}
	return safeWorkspaceGitRequestID(requestID), method, route
}

func safeWorkspaceGitRequestID(value string) string {
	value = strings.TrimSpace(value)
	if value == "" || len(value) > 64 {
		return "unavailable"
	}
	for _, r := range value {
		if !((r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' || r == '.') {
			return "invalid"
		}
	}
	return value
}

// handleChanges lists changed files (git status --porcelain).
func (s *server) handleChanges(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeProblem(w, http.StatusMethodNotAllowed, "method not allowed", "use GET")
		return
	}
	root := workspaceRoot(r)
	if !s.requireWorkspaceSession(w, r, root, r.URL.Query().Get("sessionID")) {
		return
	}
	res, ok := runWorkspaceGitRequest(w, r, root, "git status --porcelain")
	if !ok {
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": parsePorcelain(res.Output)})
}

// handleDiff returns the working-tree diff (git diff).
func (s *server) handleDiff(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeProblem(w, http.StatusMethodNotAllowed, "method not allowed", "use GET")
		return
	}
	root := workspaceRoot(r)
	if !s.requireWorkspaceSession(w, r, root, r.URL.Query().Get("sessionID")) {
		return
	}
	if !s.authorizeBackupDiff(w, r, root, "") {
		return
	}
	res, ok := runWorkspaceGitRequest(w, r, root, "git --no-pager diff")
	if !ok {
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"diff": res.Output})
}

type changeItem struct {
	Status string `json:"status"`
	Path   string `json:"path"`
}

// parsePorcelain parses `git status --porcelain` output into change items.
func parsePorcelain(out string) []changeItem {
	var items []changeItem
	for _, line := range strings.Split(out, "\n") {
		if len(line) < 4 {
			continue
		}
		status := strings.TrimSpace(line[:2])
		path := strings.TrimSpace(line[3:])
		if i := strings.Index(path, " -> "); i >= 0 {
			path = path[i+4:]
		}
		items = append(items, changeItem{Status: status, Path: path})
	}
	return items
}

// handleApprovals lists approvals (default: pending).
func (s *server) handleApprovals(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeProblem(w, http.StatusMethodNotAllowed, "method not allowed", "use GET")
		return
	}
	if !s.expireApprovals(w, r) {
		return
	}
	status := r.URL.Query().Get("status")
	switch status {
	case "", session.ApprovalPending:
		status = session.ApprovalPending
	case session.ApprovalApproved, session.ApprovalDenied, session.ApprovalExpired:
	case "all":
		status = ""
	default:
		writeProblem(w, http.StatusBadRequest, "invalid status", "status must be pending, approved, denied, expired, or all")
		return
	}
	list, err := s.st.ListApprovals(r.Context(), status, parseLimit(r.URL.Query().Get("limit"), 100, 500))
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "list failed", err.Error())
		return
	}
	visible := list[:0]
	for _, item := range list {
		allowed, err := s.apiSubjectOwnsTemporarySession(r, item.Session)
		if err != nil {
			writeProblem(w, http.StatusInternalServerError, "list failed", "temporary session ownership could not be checked")
			return
		}
		if allowed {
			visible = append(visible, item)
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": visible})
}

func (s *server) expireApprovals(w http.ResponseWriter, r *http.Request) bool {
	if _, err := s.st.ExpireApprovals(r.Context(), time.Now().UnixMilli()); err != nil {
		writeProblem(w, http.StatusInternalServerError, "approval expiry failed", "approval status could not be refreshed")
		return false
	}
	return true
}

// handleApprovalGet returns one approval.
func (s *server) handleApprovalGet(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeProblem(w, http.StatusMethodNotAllowed, "method not allowed", "use GET")
		return
	}
	if !s.expireApprovals(w, r) {
		return
	}
	ap, err := s.st.GetApproval(r.Context(), r.PathValue("id"))
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "lookup failed", err.Error())
		return
	}
	if ap == nil {
		writeProblem(w, http.StatusNotFound, "not found", "no approval "+r.PathValue("id"))
		return
	}
	writeJSON(w, http.StatusOK, ap)
}

// approvalDecisionForAction maps an approval action to its persisted decision.
func approvalDecisionForAction(action string) (string, bool) {
	switch action {
	case "allow", "allow-always", "allow-session":
		return session.ApprovalApproved, true
	case "deny":
		return session.ApprovalDenied, true
	default:
		return "", false
	}
}

// replayDecidedApproval answers a request for an already-decided approval. A
// repeat of the same decision is an idempotent success: 200 with the current
// record and a replay marker, without re-running any side effects. Any other
// terminal state, or a rule-saving action on an approval that is already
// decided, is a conflict. It reports whether it wrote a response.
func (s *server) replayDecidedApproval(w http.ResponseWriter, ap *session.Approval, decision, action string) bool {
	if ap.Status == session.ApprovalPending {
		return false
	}
	// allow-always and allow-session also save a rule. The record does not say
	// which allow was applied, so only plain allow and deny replay here; a retry
	// of the rule-saving actions is answered by the Idempotency-Key cache.
	if ap.Status == decision && (action == "allow" || action == "deny") {
		w.Header().Set("X-CreateCode-Idempotent-Replay", "true")
		writeJSON(w, http.StatusOK, ap)
		return true
	}
	if ap.Status == session.ApprovalExpired {
		writeProblem(w, http.StatusConflict, "already decided", "the approval expired")
		return true
	}
	writeProblem(w, http.StatusConflict, "already decided", "the approval was already "+ap.Status)
	return true
}

// handleApprovalAction decides a pending approval. action is allow, deny, or
// allow-always (which also writes the decision back to .createcode/permissions).
func (s *server) handleApprovalAction(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeProblem(w, http.StatusMethodNotAllowed, "method not allowed", "use POST")
		return
	}
	if !s.expireApprovals(w, r) {
		return
	}
	id, action := r.PathValue("id"), r.PathValue("action")
	ap, err := s.st.GetApproval(r.Context(), id)
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "lookup failed", err.Error())
		return
	}
	if ap == nil {
		writeProblem(w, http.StatusNotFound, "not found", "no approval "+id)
		return
	}
	decision, ok := approvalDecisionForAction(action)
	if !ok {
		writeProblem(w, http.StatusBadRequest, "invalid action", "want allow, deny, allow-always, or allow-session")
		return
	}
	// A retried request (double tap, offline recovery) must be safe: the same
	// decision replays the current record, a different decision stays a conflict.
	if s.replayDecidedApproval(w, ap, decision, action) {
		return
	}
	var permissionRoot string
	if action == "allow-always" {
		sess, err := s.st.GetSession(r.Context(), ap.Session)
		if err != nil {
			writeProblem(w, http.StatusConflict, "workspace unavailable", "the approval session workspace could not be found")
			return
		}
		root, err := filepath.Abs(sess.CWD)
		if err != nil {
			writeProblem(w, http.StatusConflict, "workspace unavailable", "the approval session workspace could not be resolved")
			return
		}
		if info, err := os.Stat(root); err != nil || !info.IsDir() {
			writeProblem(w, http.StatusConflict, "workspace unavailable", "the approval session workspace is no longer available")
			return
		}
		permissionRoot = root
	}
	by := "unknown"
	if info, ok := authFrom(r.Context()); ok {
		by = info.subject
	}
	decided, err := s.st.DecideApproval(r.Context(), id, decision, by, time.Now().UnixMilli())
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "decide failed", err.Error())
		return
	}
	if !decided {
		// Another request won the race. Re-read and apply the same replay rules.
		current, err := s.st.GetApproval(r.Context(), id)
		if err != nil {
			writeProblem(w, http.StatusInternalServerError, "lookup failed", err.Error())
			return
		}
		if current == nil {
			writeProblem(w, http.StatusNotFound, "not found", "no approval "+id)
			return
		}
		if s.replayDecidedApproval(w, current, decision, action) {
			return
		}
		writeProblem(w, http.StatusConflict, "already decided", "the approval is not pending (decided or expired)")
		return
	}
	s.emitSession(ap.Session, "approval", map[string]string{"id": id, "status": decision, "by": by})
	if action == "allow-session" {
		// Remember the decision for the rest of this server process only, scoped
		// to this session and tool. Other sessions still ask.
		allowToolForSession(s.st, ap.Session, ap.Tool)
	}
	if permissionRoot != "" && !workspacetrust.IsTrusted(permissionRoot) {
		// Restricted Mode ignores the repository's allow rules, so writing one
		// would not stop the next prompt. Remember it for this session instead;
		// trusting the folder makes "always" persistent.
		allowToolForSession(s.st, ap.Session, ap.Tool)
	} else if permissionRoot != "" {
		if err := approval.AppendPermission(permissionRoot, "allow", ap.Tool); err != nil {
			writeProblem(w, http.StatusInternalServerError, "permission save failed", "the approval was allowed, but the project permission could not be saved")
			return
		}
	}
	updated, _ := s.st.GetApproval(r.Context(), id)
	writeJSON(w, http.StatusOK, updated)
}

// handleRun returns one run as an Operation: {name, done, metadata, response?|
// error?}. done is false while pending/running; exactly one of response/error is
// set when done.
func (s *server) handleRun(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeProblem(w, http.StatusMethodNotAllowed, "method not allowed", "use GET")
		return
	}
	if s.ledger == nil {
		writeProblem(w, http.StatusNotImplemented, "runs unavailable", "no run ledger configured")
		return
	}
	id := r.PathValue("id")
	rn, err := s.ledger.GetRun(r.Context(), id)
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "lookup failed", err.Error())
		return
	}
	if rn == nil {
		writeProblem(w, http.StatusNotFound, "not found", "no run "+id)
		return
	}
	op := map[string]any{
		"name":     rn.ID,
		"done":     false,
		"metadata": map[string]any{"status": rn.Status, "sessionID": rn.SessionID, "kind": rn.Kind, "agentName": rn.AgentName},
	}
	switch rn.Status {
	case run.StatusCompleted:
		op["done"] = true
		op["response"] = rn.Response
	case run.StatusFailed, run.StatusCancelled, run.StatusInterrupted:
		op["done"] = true
		op["error"] = rn.Error
	}
	writeJSON(w, http.StatusOK, op)
}

// handleJobs lists work-queue jobs (kind='job' runs) with cursor pagination.
func (s *server) handleJobs(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeProblem(w, http.StatusMethodNotAllowed, "method not allowed", "use GET")
		return
	}
	if s.ledger == nil {
		writeProblem(w, http.StatusNotImplemented, "jobs unavailable", "no run ledger configured")
		return
	}
	limit := parseLimit(r.URL.Query().Get("limit"), 50, 200)
	offset := decodeCursor(r.URL.Query().Get("cursor"))
	var items []run.Job
	var err error
	if info, authenticated := authFrom(r.Context()); authenticated && !info.scopes["admin"] {
		items, err = s.ledger.ListJobsPageForSubject(r.Context(), r.URL.Query().Get("status"), limit, offset, info.subject)
	} else {
		items, err = s.ledger.ListJobsPage(r.Context(), r.URL.Query().Get("status"), limit, offset)
	}
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "list failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, pageResponse(items, limit, offset, len(items)))
}

// pageResponse builds the {items, nextCursor} list envelope. nextCursor is set
// only when a full page was returned (more may follow).
func pageResponse(items any, limit, offset, got int) map[string]any {
	next := ""
	if got == limit {
		next = encodeCursor(offset + got)
	}
	return map[string]any{"items": items, "nextCursor": next}
}

func parseLimit(raw string, def, max int) int {
	n, err := strconv.Atoi(raw)
	if err != nil || n <= 0 {
		return def
	}
	if n > max {
		return max
	}
	return n
}

func encodeCursor(offset int) string {
	return base64.RawURLEncoding.EncodeToString([]byte(strconv.Itoa(offset)))
}

func decodeCursor(s string) int {
	if s == "" {
		return 0
	}
	b, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil {
		return 0
	}
	n, err := strconv.Atoi(string(b))
	if err != nil || n < 0 {
		return 0
	}
	return n
}

// parseEventTypeFilter reads the optional type query parameter. It accepts
// repeated values and comma-separated lists and returns nil when no filter was
// requested.
func parseEventTypeFilter(raw []string) map[string]bool {
	types := map[string]bool{}
	for _, value := range raw {
		for _, part := range strings.Split(value, ",") {
			if typ := strings.TrimSpace(part); typ != "" {
				types[typ] = true
			}
		}
	}
	if len(types) == 0 {
		return nil
	}
	return types
}

// eventPayloadRunID extracts the run id a persisted event payload refers to.
func eventPayloadRunID(payload string) string {
	var data map[string]any
	if json.Unmarshal([]byte(payload), &data) != nil {
		return ""
	}
	for _, key := range []string{"runID", "run_id", "RunID"} {
		if value, ok := data[key].(string); ok && value != "" {
			return value
		}
	}
	return ""
}

func eventMatchesFilter(typ, runID, filterRunID string, types map[string]bool) bool {
	if len(types) > 0 && !types[typ] {
		return false
	}
	if filterRunID != "" && runID != filterRunID {
		return false
	}
	return true
}

// handleEventsHistory returns persisted events after ?since= (non-streaming).
func (s *server) handleEventsHistory(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeProblem(w, http.StatusMethodNotAllowed, "method not allowed", "use GET")
		return
	}
	since := int64(0)
	if v := r.URL.Query().Get("since"); v != "" {
		if n, err := strconv.ParseInt(v, 10, 64); err == nil {
			since = n
		}
	}
	eventSession := r.URL.Query().Get("session")
	if allowed, err := s.apiSubjectOwnsTemporarySession(r, eventSession); err != nil {
		writeProblem(w, http.StatusInternalServerError, "events unavailable", "temporary session ownership could not be checked")
		return
	} else if eventSession != "" && !allowed {
		writeProblem(w, http.StatusNotFound, "not found", "no session "+eventSession)
		return
	}
	items, err := s.st.EventsSince(r.Context(), eventSession, since, parseLimit(r.URL.Query().Get("limit"), 200, 1000))
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "events unavailable", err.Error())
		return
	}
	items, err = s.visibleSessionEvents(r, items)
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "events unavailable", "temporary session ownership could not be checked")
		return
	}
	typeFilter := parseEventTypeFilter(r.URL.Query()["type"])
	filterRunID := strings.TrimSpace(r.URL.Query().Get("runID"))
	if typeFilter != nil || filterRunID != "" {
		filtered := items[:0]
		for _, item := range items {
			if eventMatchesFilter(item.Type, eventPayloadRunID(item.Payload), filterRunID, typeFilter) {
				filtered = append(filtered, item)
			}
		}
		items = filtered
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

// handleEvents streams bus events as Server-Sent Events. It replays events
// after Last-Event-ID (or ?since=) and sends a "resync" event when the requested
// id is older than the retained window.
func (s *server) handleEvents(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeProblem(w, http.StatusMethodNotAllowed, "method not allowed", "use GET")
		return
	}
	flusher, ok := w.(http.Flusher)
	if !ok || s.bus == nil {
		writeProblem(w, http.StatusInternalServerError, "streaming unsupported", "server cannot stream events")
		return
	}
	eventSession := r.URL.Query().Get("session")
	if eventSession != "" {
		allowed, err := s.apiSubjectOwnsTemporarySession(r, eventSession)
		if err != nil {
			writeProblem(w, http.StatusInternalServerError, "events unavailable", "temporary session ownership could not be checked")
			return
		}
		if !allowed {
			writeProblem(w, http.StatusNotFound, "not found", "no session "+eventSession)
			return
		}
	}
	since := int64(0)
	if v := strings.TrimSpace(r.Header.Get("Last-Event-ID")); v != "" {
		if n, err := strconv.ParseInt(v, 10, 64); err == nil {
			since = n
		}
	}
	// A revived browser stream sends ?since= while the browser's native retry
	// sends Last-Event-ID; resume from whichever is further along so a retry
	// of a revived stream never replays events twice.
	if q := r.URL.Query().Get("since"); q != "" {
		if n, err := strconv.ParseInt(q, 10, 64); err == nil && n > since {
			since = n
		}
	}
	typeFilter := parseEventTypeFilter(r.URL.Query()["type"])
	filterRunID := strings.TrimSpace(r.URL.Query().Get("runID"))

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.WriteHeader(http.StatusOK)
	fmt.Fprint(w, ": connected\n\n")
	// A short reconnect delay lets mobile EventSource clients recover quickly
	// after the OS suspends them.
	fmt.Fprint(w, "retry: 3000\n\n")
	flusher.Flush()

	sub, err := s.bus.SubscribeFiltered(eventSession, since)
	if errors.Is(err, core.ErrReplayGap) {
		replayed := false
		if s.st != nil {
			if rows, derr := s.st.EventsSince(r.Context(), eventSession, since, 500); derr == nil {
				rows, derr = s.visibleSessionEvents(r, rows)
				if derr != nil {
					return
				}
				if len(rows) > 0 && rows[0].ID > since+1 {
					writeSSE(w, core.Event{ID: rows[0].ID - 1, Type: "resync", Data: json.RawMessage(`{"reason":"replay gap"}`)})
				}
				for _, ev := range rows {
					if !eventMatchesFilter(ev.Type, eventPayloadRunID(ev.Payload), filterRunID, typeFilter) {
						continue
					}
					writeSSE(w, core.Event{ID: ev.ID, Type: ev.Type, Data: json.RawMessage(ev.Payload)})
				}
				// Rows existed even when the type/run filters excluded every one:
				// that is not a replay gap, so no synthetic resync is needed.
				replayed = len(rows) > 0
				flusher.Flush()
			}
		}
		if !replayed {
			writeSSE(w, core.Event{ID: s.bus.LastID(), Type: "resync", Data: json.RawMessage(`{"reason":"replay gap"}`)})
			flusher.Flush()
		}
		sub, err = s.bus.SubscribeFiltered(eventSession, s.bus.LastID())
	}
	if err != nil {
		return
	}
	defer sub.Close()

	ka := s.keepalive
	if ka <= 0 {
		ka = 15 * time.Second
	}
	ticker := time.NewTicker(ka)
	defer ticker.Stop()

	ctx := r.Context()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			fmt.Fprint(w, ": keepalive\n\n")
			flusher.Flush()
		case e, ok := <-sub.Events():
			if !ok {
				return
			}
			allowed, err := s.apiSubjectOwnsTemporarySession(r, e.Session)
			if err != nil {
				return
			}
			if !allowed {
				continue
			}
			if !eventMatchesFilter(e.Type, eventPayloadRunID(string(e.Data)), filterRunID, typeFilter) {
				continue
			}
			writeSSE(w, e)
			flusher.Flush()
		}
	}
}

func writeSSE(w io.Writer, e core.Event) {
	data := e.Data
	if len(data) == 0 {
		data = json.RawMessage(`{}`)
	}
	data = sanitizeEventJSON(data)
	fmt.Fprintf(w, "id: %d\nevent: %s\ndata: %s\n\n", e.ID, e.Type, data)
}

// sanitizeEventJSON sanitizes string values just before an event leaves the
// server. The durable event log keeps the raw payload; only the wire copy is
// cleaned so control bytes and ANSI escapes cannot reach a terminal client.
func sanitizeEventJSON(data []byte) []byte {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return data
	}
	changed := false
	v = sanitizeEventValue(v, &changed)
	if !changed {
		return data
	}
	out, err := json.Marshal(v)
	if err != nil {
		return data
	}
	return out
}

func sanitizeEventValue(v any, changed *bool) any {
	switch x := v.(type) {
	case string:
		clean, _ := textutil.SanitizeToolOutput(x)
		if clean != x {
			*changed = true
		}
		return clean
	case []any:
		for i := range x {
			x[i] = sanitizeEventValue(x[i], changed)
		}
		return x
	case map[string]any:
		for k, item := range x {
			x[k] = sanitizeEventValue(item, changed)
		}
		return x
	default:
		return v
	}
}

type injectRequest struct {
	Session string `json:"session"`
	RunID   string `json:"runID,omitempty"`
	Text    string `json:"text"`
}

func (s *server) activeInjectTarget(w http.ResponseWriter, r *http.Request, sessionID, runID string) (string, *agent.Agent, bool) {
	sessionID = strings.TrimSpace(sessionID)
	runID = strings.TrimSpace(runID)
	if sessionID == "" {
		writeProblem(w, http.StatusBadRequest, "session required", "a running session is required")
		return "", nil, false
	}
	if s.st == nil || s.live == nil || s.agents == nil {
		writeProblem(w, http.StatusServiceUnavailable, "agent unavailable", "the running agent could not be checked")
		return "", nil, false
	}
	sess, err := s.st.GetSession(r.Context(), sessionID)
	if err != nil || sess == nil {
		writeProblem(w, http.StatusNotFound, "session not found", "the session does not exist")
		return "", nil, false
	}
	owned, err := s.apiSubjectOwnsTemporarySession(r, sessionID)
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "session unavailable", "temporary session ownership could not be checked")
		return "", nil, false
	}
	if !owned {
		writeProblem(w, http.StatusNotFound, "session not found", "the session does not exist")
		return "", nil, false
	}
	if !s.requireWorkspaceSession(w, r, sess.CWD, sessionID) {
		return "", nil, false
	}
	if strings.TrimSpace(r.Header.Get("Idempotency-Key")) != "" && runID == "" {
		writeProblem(w, http.StatusBadRequest, "run id required", "idempotent instruction requests must identify their active Run")
		return "", nil, false
	}

	active := s.live.Active()
	if runID == "" {
		for candidate, activeSession := range active {
			if activeSession == sessionID {
				if runID != "" {
					writeProblem(w, http.StatusConflict, "ambiguous active run", "the session has more than one active run")
					return "", nil, false
				}
				runID = candidate
			}
		}
	}
	if runID == "" || active[runID] != sessionID {
		writeProblem(w, http.StatusConflict, "run is no longer active", "the instruction can only be added to the specified active Run")
		return "", nil, false
	}
	ag, ok := s.agents.get(sessionID)
	if !ok || ag == nil {
		writeProblem(w, http.StatusConflict, "agent is not accepting instructions", "the active Run has no injectable agent")
		return "", nil, false
	}
	return runID, ag, true
}

func (s *server) handleInject(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet {
		s.handleInjectList(w, r)
		return
	}
	if r.Method != http.MethodPost {
		writeProblem(w, http.StatusMethodNotAllowed, "method not allowed", "use GET or POST")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	var body injectRequest
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeProblem(w, http.StatusBadRequest, "invalid JSON body", "the request body could not be parsed")
		return
	}
	body.Session = strings.TrimSpace(body.Session)
	body.Text = strings.TrimSpace(body.Text)
	if body.Session == "" || body.Text == "" {
		writeProblem(w, http.StatusBadRequest, "instruction required", "session and text are required")
		return
	}
	runID, ag, ok := s.activeInjectTarget(w, r, body.Session, body.RunID)
	if !ok {
		return
	}
	if !ag.Inject(body.Text) {
		writeProblem(w, http.StatusConflict, "agent is not accepting instructions", "the active Run has not started accepting instructions or is already finishing")
		return
	}
	pending := ag.Pending()
	s.emitSession(body.Session, "inject", map[string]any{"runID": runID, "pending": pending})
	writeJSON(w, http.StatusOK, map[string]any{"runID": runID, "session": body.Session, "pending": pending})
}

// handleInjectList reports the queued instruction texts of the session's
// active run. It uses the same session/ownership/workspace checks as POST and
// returns an empty list, not an error, when no run is active.
func (s *server) handleInjectList(w http.ResponseWriter, r *http.Request) {
	sessionID := strings.TrimSpace(r.URL.Query().Get("session"))
	runID := strings.TrimSpace(r.URL.Query().Get("runID"))
	if sessionID == "" {
		writeProblem(w, http.StatusBadRequest, "session required", "a session is required")
		return
	}
	if s.st == nil || s.live == nil {
		writeProblem(w, http.StatusServiceUnavailable, "agent unavailable", "the running agent could not be checked")
		return
	}
	sess, err := s.st.GetSession(r.Context(), sessionID)
	if err != nil || sess == nil {
		writeProblem(w, http.StatusNotFound, "session not found", "the session does not exist")
		return
	}
	owned, err := s.apiSubjectOwnsTemporarySession(r, sessionID)
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "session unavailable", "temporary session ownership could not be checked")
		return
	}
	if !owned {
		writeProblem(w, http.StatusNotFound, "session not found", "the session does not exist")
		return
	}
	if !s.requireWorkspaceSession(w, r, sess.CWD, sessionID) {
		return
	}
	active := s.live.Active()
	if runID == "" {
		for candidate, activeSession := range active {
			if activeSession == sessionID {
				runID = candidate
				break
			}
		}
	}
	if runID == "" || active[runID] != sessionID {
		writeJSON(w, http.StatusOK, map[string]any{"runID": "", "session": sessionID, "pending": []string{}})
		return
	}
	texts := []string{}
	if ag, ok := s.agents.get(sessionID); ok && ag != nil {
		if pending := ag.PendingTexts(); pending != nil {
			texts = pending
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"runID": runID, "session": sessionID, "pending": texts})
}

func (s *server) handleCancel(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, errMap(fmt.Errorf("use POST")))
		return
	}
	var body struct {
		RunID   string `json:"runID"`
		Session string `json:"session"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, errMap(fmt.Errorf("invalid JSON body")))
		return
	}
	switch {
	case strings.TrimSpace(body.RunID) != "":
		local := s.live.Cancel(body.RunID)
		if s.ledger != nil {
			_ = s.ledger.RequestStop(r.Context(), body.RunID)
		}
		if !local && !s.runStoppable(r.Context(), body.RunID) {
			writeJSON(w, http.StatusNotFound, errMap(fmt.Errorf("no live run %s", body.RunID)))
			return
		}
		status := http.StatusOK
		if !local {
			status = http.StatusAccepted
		}
		writeJSON(w, status, map[string]string{"cancelled": body.RunID})
		s.emit("cancel", map[string]string{"runID": body.RunID})
	case strings.TrimSpace(body.Session) != "":
		local := s.live.CancelBySession(body.Session)
		flagged := 0
		if s.ledger != nil {
			flagged, _ = s.ledger.RequestStopSession(r.Context(), body.Session)
		}
		if !local && flagged == 0 {
			writeJSON(w, http.StatusNotFound, errMap(fmt.Errorf("no live run for session %s", body.Session)))
			return
		}
		status := http.StatusOK
		if !local {
			status = http.StatusAccepted
		}
		writeJSON(w, status, map[string]string{"cancelled": body.Session})
		s.emitSession(body.Session, "cancel", map[string]string{"session": body.Session})
	default:
		writeJSON(w, http.StatusBadRequest, errMap(fmt.Errorf("runID or session is required")))
	}
}

// runStoppable reports whether a run exists and can be stopped out of process
// (durable stop request), so /cancel accepts a run running elsewhere.
func (s *server) runStoppable(ctx context.Context, runID string) bool {
	if s.ledger == nil {
		return false
	}
	rn, err := s.ledger.GetRun(ctx, runID)
	if err != nil || rn == nil {
		return false
	}
	return rn.Status == run.StatusRunning || rn.Status == run.StatusPending
}

func (s *server) handleStatus(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSON(w, http.StatusMethodNotAllowed, errMap(fmt.Errorf("use GET")))
		return
	}
	snap, err := s.snapshot(r.Context())
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, errMap(err))
		return
	}
	writeJSON(w, http.StatusOK, snap)
}

type liveAgentStatus struct {
	RunID   string `json:"runID,omitempty"`
	Session string `json:"session"`
	Pending int    `json:"pending"`
}

type statusSnapshot struct {
	Runs              []run.Run                  `json:"runs"`
	Jobs              []run.Job                  `json:"jobs"`
	Live              []liveAgentStatus          `json:"live"`
	ExecutionCapacity *executionCapacitySnapshot `json:"executionCapacity,omitempty"`
}

type executionCapacitySnapshot struct {
	Limit      int                    `json:"limit"`
	Occupied   int                    `json:"occupied"`
	ObservedAt int64                  `json:"observedAt"`
	ActiveRuns []executionCapacityRun `json:"activeRuns"`
}

type executionCapacityRun struct {
	RunID     string `json:"runID"`
	SessionID string `json:"sessionID"`
	Prompt    string `json:"prompt,omitempty"`
	CWD       string `json:"cwd,omitempty"`
}

func (s *server) snapshot(ctx context.Context) (statusSnapshot, error) {
	runs, err := s.ledger.ListRuns(ctx, 100)
	if err != nil {
		return statusSnapshot{}, err
	}
	jobs, err := s.ledger.ListJobs(ctx, "")
	if err != nil {
		return statusSnapshot{}, err
	}
	active := s.live.Active()
	var executionCapacity *executionCapacitySnapshot
	if s.sem != nil {
		capacity := &executionCapacitySnapshot{
			Limit:      cap(s.sem),
			Occupied:   len(s.sem),
			ObservedAt: time.Now().UnixMilli(),
			ActiveRuns: make([]executionCapacityRun, 0, len(active)),
		}
		for runID, sessionID := range active {
			activeRun := executionCapacityRun{RunID: runID, SessionID: sessionID}
			if runRecord, getErr := s.ledger.GetRun(ctx, runID); getErr == nil && runRecord != nil {
				activeRun.Prompt = runRecord.Prompt
				activeRun.CWD = runRecord.CWD
			}
			capacity.ActiveRuns = append(capacity.ActiveRuns, activeRun)
		}
		sort.Slice(capacity.ActiveRuns, func(i, j int) bool {
			if capacity.ActiveRuns[i].SessionID != capacity.ActiveRuns[j].SessionID {
				return capacity.ActiveRuns[i].SessionID < capacity.ActiveRuns[j].SessionID
			}
			return capacity.ActiveRuns[i].RunID < capacity.ActiveRuns[j].RunID
		})
		executionCapacity = capacity
	}
	sessionToRun := map[string]string{}
	for rid, sid := range active {
		sessionToRun[sid] = rid
	}
	live := make([]liveAgentStatus, 0)
	for sid, p := range s.agents.pending() {
		live = append(live, liveAgentStatus{RunID: sessionToRun[sid], Session: sid, Pending: p})
	}
	return statusSnapshot{Runs: runs, Jobs: jobs, Live: live, ExecutionCapacity: executionCapacity}, nil
}

func resolveSessionModel(configured, stored string) string {
	if strings.TrimSpace(stored) == "" {
		return model.ResolveID(configured)
	}
	return model.ResolveID(stored)
}

// runPromptCore executes one prompt end-to-end. When live/agents are non-nil the
// run is registered as cancellable and injectable.
func runPromptCore(ctx context.Context, st *session.Store, live *run.LiveRegistry, agents *agentRegistry, ledger *run.Store, sessionID, cwd, prompt, mode string) (string, string, error) {
	if cwd == "" {
		cwd, _ = os.Getwd()
	}
	mode = defaultRunMode(cwd, mode)
	normMode, err := agent.NormalizeMode(mode)
	if err != nil {
		return sessionID, "", promptFail(http.StatusBadRequest, err)
	}
	mode = normMode
	plan := promptPlanFromContext(ctx)
	cfg, err := config.LoadFor(cwd)
	if err != nil {
		return sessionID, "", promptFail(http.StatusInternalServerError, err)
	}
	cfg.Model = model.ResolveID(cfg.Model)
	if sessionID != "" {
		stored, getErr := st.GetSession(ctx, sessionID)
		if getErr != nil {
			return sessionID, "", promptFail(http.StatusNotFound, getErr)
		}
		cfg.Model = resolveConfiguredModel(cfg.Model, stored.Model).Model
	}
	ws, err := tool.NewWorkspace(cwd)
	if err != nil {
		return sessionID, "", promptFail(http.StatusBadRequest, err)
	}
	ws.Profile = cfg.Profile
	spec, specErr := loadAuditSpec(ws.Root, plan.Goal, plan.Audit, plan.AuditCmds)
	if specErr != nil {
		return sessionID, "", promptFail(http.StatusBadRequest, specErr)
	}
	if spec == nil && strings.TrimSpace(plan.Done) != "" {
		warnAuditUndefined("serve")
	}
	selectedName := ""
	if selected, ok := ctx.Value(selectedAgentKey{}).(session.AgentDef); ok {
		selectedName = selected.Name
	}
	toolsCfg, err := loadToolsConfig(ws.Root)
	if err != nil {
		return sessionID, "", promptFail(http.StatusInternalServerError, err)
	}
	promptSearch, err := toolsSearchProvider(toolsCfg, selectedName, "", false)
	if err != nil {
		return sessionID, "", promptFail(http.StatusInternalServerError, err)
	}
	if sessionID == "" {
		sessionID, err = st.CreateProjectSession(ctx, core.TruncateRunes(prompt, 60), ws.Root, cfg.Model)
		if err != nil {
			return "", "", promptFail(http.StatusInternalServerError, err)
		}
		_ = st.SetSessionMode(ctx, sessionID, mode)
	}
	var approvedPlan *session.Plan
	if mode == agent.ModeBuild {
		p, gateErr := st.PlanGate(ctx, sessionID)
		if gateErr != nil {
			return sessionID, "", promptFail(http.StatusConflict, gateErr)
		}
		if p != nil && p.Status == session.PlanStatusApproved {
			approvedPlan = p
		}
	}
	var planFiles []string
	if approvedPlan != nil {
		planFiles = approvedPlan.Files
	}
	approvalMode := approval.ModeFromEnv(false)
	riskCtx, _ := sandboxmode.Setup(ws, approvalMode, planFiles)
	history, _, err := st.HistoryAfterCompaction(ctx, sessionID)
	if err != nil {
		return sessionID, "", promptFail(http.StatusInternalServerError, err)
	}
	if err := hydratePromptHistoryImages(ctx, st, sessionID, cwd, history); err != nil {
		return sessionID, "", promptFail(http.StatusBadRequest, err)
	}
	var workspaceSuggestion string
	temporarySession, err := st.IsTemporarySession(ctx, sessionID)
	if err != nil {
		return sessionID, "", promptFail(http.StatusInternalServerError, err)
	}
	if temporarySession && !hasAssistantMessage(history) {
		projects, projectErr := st.ListProjects(ctx)
		if projectErr != nil {
			return sessionID, "", promptFail(http.StatusInternalServerError, projectErr)
		}
		workspaceSuggestion = firstWorkspaceSuggestionPrompt(projects)
	}
	foundPersistedPrompt := false
	if ctx.Value(persistedPromptKey{}) == true {
		for i := len(history) - 1; i >= 0; i-- {
			if history[i].Role == provider.RoleUser && history[i].Content == prompt {
				foundPersistedPrompt = true
				history = append(history[:i], history[i+1:]...)
				break
			}
		}
	}
	cp, err := checkpoint.New(st.DB())
	if err != nil {
		return sessionID, "", promptFail(http.StatusInternalServerError, err)
	}
	checkpointRunID := core.RunIDFromContext(ctx)
	if checkpointRunID == "" {
		checkpointRunID = core.StopRunIDFromContext(ctx)
	}
	// beforeIDs maps a workspace-relative path to the checkpoint row its
	// before-hook just wrote, so the after-hook can fill in after_content.
	beforeIDs := &checkpointBeforeIDs{ids: map[string]int64{}}
	ws.SetBeforeWriteOp(func(rel string, existed bool, old []byte, operation string) {
		id, err := cp.SaveOpAtRootID(ctx, sessionID, ws.Root, rel, existed, old, checkpointRunID, operation, checkpoint.OriginAgent)
		if err != nil {
			return
		}
		// Hooks can run concurrently (parallel tools), so the map is
		// mutex-protected; a later write to the same path overwrites the id.
		beforeIDs.mu.Lock()
		beforeIDs.ids[rel] = id
		beforeIDs.mu.Unlock()
	})
	ws.SetAfterWriteOp(func(rel string, exists bool, data []byte, operation string) {
		beforeIDs.mu.Lock()
		id, ok := beforeIDs.ids[rel]
		delete(beforeIDs.ids, rel)
		beforeIDs.mu.Unlock()
		if ok {
			_ = cp.SetAfter(ctx, id, exists, data)
		}
	})
	if askOpts, ok := tool.AskOptionsFromContext(ctx); ok && askOpts.Session == "" {
		askOpts.Session = sessionID
		ctx = tool.WithAsk(ctx, askOpts)
	}
	client := provider.ForModelWithKeys(cfg.BaseURL, configKeyPool(cfg), cfg.Model)
	var parentAgent *agent.Agent
	registry := core.BuildRegistry(core.RegistryOptions{
		WS:   ws,
		Mode: mode,
		Ctx:  ctx,
		MCP:  true,
		TaskRunner: func(ctx context.Context, req tool.TaskRequest) (string, error) {
			return agentrun.SubAgentRunner(cfg, ws)(ctx, req.Prompt)
		},
		ParentHistory: func() []provider.Message {
			if parentAgent != nil {
				return parentAgent.History()
			}
			return history
		},
		ExtraTools:     configuredTools(toolsCfg),
		SearchProvider: promptSearch,
		PlanSink: func(steps []tool.PlanStep) error {
			payload, err := json.Marshal(steps)
			if err != nil {
				return err
			}
			_, err = st.AppendEvent(ctx, sessionID, "plan", string(payload))
			return err
		},
		SubmitPlanSink: func(sub tool.PlanSubmission) (int, error) {
			p, serr := st.SubmitPlan(ctx, sessionID, session.PlanInput{
				Summary:      sub.Summary,
				Steps:        sub.Steps,
				Files:        sub.Files,
				Verification: sub.Verification,
			}, "agent")
			if serr != nil {
				return 0, serr
			}
			// Tell the desktop a plan is waiting so it can show the approval card.
			if payload, merr := json.Marshal(map[string]any{"version": p.Version, "status": p.Status, "decision": "submit"}); merr == nil {
				_, _ = st.AppendEvent(ctx, sessionID, "plan", string(payload))
			}
			return p.Version, nil
		},
	})
	system := agentrun.ProjectRulesForSession(ws, sessionID)
	if selected, ok := ctx.Value(selectedAgentKey{}).(session.AgentDef); ok {
		system = agentSystemInstructions(system, selected)
	}
	if workspaceSuggestion != "" {
		system = strings.TrimSpace(system + "\n\n" + workspaceSuggestion)
	}
	if mp := agent.ModePrompt(mode); mp != "" {
		system = strings.TrimSpace(mp + "\n\n" + system)
	}
	if approvedPlan != nil {
		if constraint := session.PlanPromptConstraint(approvedPlan, 2000); constraint != "" {
			system = strings.TrimSpace(system + "\n\n" + constraint)
		}
	}
	var done func(context.Context) bool
	if plan.Done != "" {
		done = core.DoneEvaluator(ws, plan.Done)
	}
	var auditResult *audit.Result
	auditedRunID := core.RunIDFromContext(ctx)
	lastRunID := ""
	if spec != nil {
		doneBeforeAudit := done
		done = func(ctx context.Context) bool {
			if doneBeforeAudit != nil && !doneBeforeAudit(ctx) {
				return false
			}
			result := audit.Run(ctx, *spec)
			auditResult = &result
			if lastRunID != "" {
				auditedRunID = lastRunID
			}
			return result.Passed
		}
	}
	initialPrompt := core.ObjectivePrompt(plan.Goal, prompt)
	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	stopRunID := core.StopRunIDFromContext(ctx)
	if stopRunID == "" {
		stopRunID = core.RunIDFromContext(ctx)
	}
	if ledger != nil && stopRunID != "" {
		go pollStop(runCtx, cancel, ledger, stopRunID)
	}
	approvalRunID := core.RunIDFromContext(ctx)
	if approvalRunID == "" {
		approvalRunID = core.StopRunIDFromContext(ctx)
	}
	// Build mode pre-allows file edits. Sandbox mode replaces that blanket
	// allow with the risk tiers: edits inside the folder still run without a
	// prompt, while protected paths, paths outside the folder and files outside
	// an approved contract plan stop at the gate.
	policyMode := mode
	if riskCtx != nil {
		policyMode = ""
	}
	approver := approval.WithMode(approval.LoadPolicyForMode(&approval.AsyncApprover{
		Backend: approvalBackend{st: st, runID: approvalRunID, session: sessionID, onPending: approvalPushNotifierFrom(ctx)},
		Timeout: agentrun.ApprovalTimeout(),
	}, ws.Root, policyMode), approvalMode, approval.DefaultAuditLog()).WithRisk(riskCtx)
	ag := core.NewAgent(core.AgentOptions{
		Client:       client,
		Model:        cfg.Model,
		System:       system,
		Registry:     registry,
		Approver:     approver,
		History:      history,
		SessionID:    sessionID,
		AdoptRunID:   core.RunIDFromContext(ctx),
		ParentRunID:  core.StopRunIDFromContext(ctx),
		Ledger:       ledger,
		Live:         live,
		Cancel:       cancel,
		Hooks:        hooks.Load(ws.Root),
		BudgetTokens: cfg.BudgetTokens,
		BudgetSteps:  cfg.BudgetSteps,
		Fallback:     os.Getenv("CREATECODE_FALLBACK_MODEL"),
		Retries:      config.RetriesFromEnv(),
		Compact:      config.CompactFromEnv(),
		Effort:       promptEffort(ctx),
		MaxTurns:     plan.MaxTurns,
		Continuation: core.ContinuationPrompt(plan.Goal),
		Done:         done,
		Goal:         plan.Goal,
		Nudge:        autoContinueFromEnv(),
		NudgeMax:     autoContinueMaxFromEnv(),
		OnBegin: func(id, _ string) {
			lastRunID = id
		},
		OnBeginOwned: func(id, leaseID, _ string) {
			lastRunID = id
			if ledger != nil {
				_ = ledger.SetRunPlanOwned(context.WithoutCancel(ctx), id, leaseID, plan.Goal, plan.Done, plan.MaxTurns)
			}
		},
	})
	ag.SetNudgeObserver(func(e agent.NudgeEvent) {
		payload, _ := json.Marshal(e)
		_, _ = st.AppendEvent(context.WithoutCancel(ctx), sessionID, "nudge", string(payload))
	})
	parentAgent = ag
	applyPromptStrategy(ag, initialPrompt, cfg.BudgetSteps)
	if agents != nil {
		agents.add(sessionID, ag)
		defer agents.remove(sessionID)
	}
	userMessage := provider.Message{Role: provider.RoleUser, Content: initialPrompt}
	imagePaths := promptImagePaths(ctx)
	inlineImages := promptInlineImages(ctx)
	images, imageErr := loadPromptImages(cwd, imagePaths)
	if imageErr != nil {
		return sessionID, "", promptFail(http.StatusBadRequest, imageErr)
	}
	images = append(images, inlineImages...)
	if imageErr = validatePromptImageLimits(images); imageErr != nil {
		return sessionID, "", promptFail(http.StatusBadRequest, imageErr)
	}
	if len(images) > 0 {
		relativePaths, pathErr := workspaceRelativePaths(cwd, imagePaths)
		if pathErr != nil {
			return sessionID, "", promptFail(http.StatusBadRequest, pathErr)
		}
		for _, image := range inlineImages {
			relativePaths = append(relativePaths, image.Path)
		}
		userMessage.Attachments = relativePaths
		if strings.TrimSpace(initialPrompt) != "" {
			userMessage.Parts = append(userMessage.Parts, provider.TextPart(initialPrompt))
		}
		for _, image := range images {
			userMessage.Parts = append(userMessage.Parts, image.ContentPart())
		}
	}
	reply, err := ag.RunMessage(runCtx, userMessage)
	if ag.UsageUnknown() {
		_ = st.AddUsageUnknown(ctx, sessionID)
	}
	if in, out := ag.Usage(); in+out > 0 {
		_ = st.AddUsage(ctx, sessionID, in, out)
	}
	if auditResult != nil {
		runID := auditedRunID
		if lastRunID != "" {
			runID = lastRunID
		}
		if recordErr := recordAuditEvent(ctx, st, sessionID, runID, plan.Goal, *auditResult); recordErr != nil {
			return sessionID, reply, promptFail(http.StatusInternalServerError, errors.Join(err, fmt.Errorf("record audit evidence: %w", recordErr)))
		}
		logAudit(*auditResult)
		if err != nil && !auditResult.Passed {
			err = fmt.Errorf("%w: %s", err, auditFailureText(*auditResult))
		}
	}
	produced := ag.NewMessages()
	if foundPersistedPrompt && len(produced) > 0 && produced[0].Role == provider.RoleUser && produced[0].Content == prompt {
		produced = produced[1:]
	}
	appendProduced := func(appendCtx context.Context) error {
		if displayImages := promptDisplayImages(ctx); len(displayImages) > 0 {
			previews := make([]session.DisplayImageAttachment, 0, len(displayImages))
			for _, image := range displayImages {
				previews = append(previews, session.DisplayImageAttachment{Path: image.Path, MediaType: image.MediaType, Data: image.Data})
			}
			return st.AppendMessagesWithDisplayImages(appendCtx, sessionID, produced, previews)
		}
		return st.AppendMessages(appendCtx, sessionID, produced)
	}
	if err != nil {
		// A failed turn still belongs to the conversation: persist the prompt and
		// whatever the agent produced so the next turn and the UI can see it. The
		// error response is unchanged, and a write failure must not mask it.
		_ = appendProduced(context.WithoutCancel(ctx))
		if errors.Is(err, agent.ErrGoalIncomplete) {
			return sessionID, reply, promptFail(http.StatusUnprocessableEntity, err)
		}
		return sessionID, reply, promptFail(http.StatusBadGateway, err)
	}
	if appendErr := appendProduced(ctx); appendErr != nil {
		return sessionID, reply, promptFail(http.StatusInternalServerError, appendErr)
	}
	return sessionID, reply, nil
}

// hydratePromptHistoryImages restores recent workspace images and persisted
// browser uploads for follow-up turns. Missing or removed images remain visible
// as text history, with a note that their visual content is unavailable.
func hydratePromptHistoryImages(ctx context.Context, st *session.Store, sessionID, root string, history []provider.Message) error {
	remainingCount := 8
	remainingBytes := 40 << 20
	for i := len(history) - 1; i >= 0; i-- {
		if len(history[i].Attachments) == 0 {
			continue
		}
		if len(history[i].Parts) == 0 && history[i].Content != "" {
			history[i].Parts = append(history[i].Parts, provider.TextPart(history[i].Content))
		}
		omitted := 0
		for _, path := range history[i].Attachments {
			if strings.HasPrefix(path, "browser-preview/") {
				continue
			}
			if remainingCount <= 0 || remainingBytes <= 0 {
				omitted++
				continue
			}
			var image attach.Image
			if strings.HasPrefix(path, "browser-upload/") {
				mediaType, data, err := st.InlineImageByPath(ctx, sessionID, path)
				if err == nil && len(data) > 0 {
					image, err = attach.FromBytes(path, data)
					if err == nil && image.MediaType != mediaType {
						err = fmt.Errorf("stored image media type changed from %s to %s", mediaType, image.MediaType)
					}
				}
				if err != nil || len(data) == 0 {
					omitted++
					continue
				}
			} else {
				images, err := attach.LoadImages(root, []string{path})
				if err != nil || len(images) != 1 {
					omitted++
					continue
				}
				image = images[0]
			}
			if len(image.Data) > remainingBytes {
				omitted++
				continue
			}
			history[i].Parts = append(history[i].Parts, image.ContentPart())
			remainingCount--
			remainingBytes -= len(image.Data)
		}
		if omitted > 0 {
			history[i].Parts = append(history[i].Parts, provider.TextPart(fmt.Sprintf("%d previously attached image(s) are unavailable or omitted from this turn's visual context.", omitted)))
		}
	}
	return nil
}

// runQueuedJobs claims and runs queued jobs until none remain. Jobs whose
// session already has a live run stay queued so two prompts never interleave
// in one session.
func (s *server) runQueuedJobs(ctx context.Context, st *session.Store, ledger *run.Store) (int, error) {
	ctx = withApprovalPushNotifier(ctx, s.notifyPendingApproval)
	return runQueuedJobsWithSessionLock(ctx, st, ledger, s.live, s.agents, s.sem, s.lockSessionRun)
}

// runQueuedJobs is retained for one-shot CLI workers that do not share a
// serving process's session-lock registry.
func runQueuedJobs(ctx context.Context, st *session.Store, ledger *run.Store, live *run.LiveRegistry, agents *agentRegistry, sem chan struct{}) (int, error) {
	return runQueuedJobsWithSessionLock(ctx, st, ledger, live, agents, sem, nil)
}

// finishQueuedJob records the terminal state even if the execution context was
// cancelled. Without a detached, bounded settlement context, an ordinary
// cancellation could leave the already-claimed job stuck in running.
func finishQueuedJob(ctx context.Context, ledger *run.Store, jobID, status, message string) error {
	settleCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	return ledger.FinishJob(settleCtx, jobID, status, message)
}

func runQueuedJobsWithSessionLock(ctx context.Context, st *session.Store, ledger *run.Store, live *run.LiveRegistry, agents *agentRegistry, sem chan struct{}, lockSession func(string) (func(), bool)) (int, error) {
	n := 0
	for {
		if err := ctx.Err(); err != nil {
			return n, err
		}
		busy := map[string]bool{}
		if live != nil {
			for _, sessionID := range live.Active() {
				busy[sessionID] = true
			}
		}
		queued, err := ledger.ListJobs(ctx, run.JobQueued)
		if err != nil {
			return n, err
		}
		// A session lock can be occupied before its Run appears in the live
		// registry. Skip those sessions for this pass instead of claiming a job
		// and waiting with its status already changed to running.
		skipped := map[string]bool{}
		var next *run.Job
		var releaseRun func()
		var releaseSlot func()
		for i := range queued {
			candidate := &queued[i]
			if busy[candidate.SessionID] || skipped[candidate.SessionID] {
				continue
			}
			releaseSlot, err = acquireExecutionSlot(ctx, sem, 0)
			if err != nil {
				return n, err
			}
			if lockSession != nil {
				var ok bool
				releaseRun, ok = lockSession(candidate.SessionID)
				if !ok {
					releaseSlot()
					releaseSlot = nil
					skipped[candidate.SessionID] = true
					continue
				}
			}
			next = candidate
			break
		}
		if next == nil {
			return n, nil
		}
		job, err := ledger.ClaimJobByID(ctx, next.ID)
		if err != nil {
			releaseSlot()
			if releaseRun != nil {
				releaseRun()
			}
			return n, err
		}
		if job == nil {
			releaseSlot()
			if releaseRun != nil {
				releaseRun()
			}
			continue
		}
		unlock, lockErr := LockWorkspace(ctx, st, job.SessionID, job.CWD)
		if lockErr != nil {
			status, message := jobStatusFor(lockErr)
			finishErr := finishQueuedJob(ctx, ledger, job.ID, status, message)
			releaseSlot()
			if releaseRun != nil {
				releaseRun()
			}
			if finishErr != nil {
				return n, finishErr
			}
			n++
			continue
		}
		unlock()
		jobCtx := ctx
		if job.Effort != "" {
			jobCtx = withPromptEffort(jobCtx, job.Effort)
		}
		if job.AgentName != "" && st != nil {
			if selected, err := st.GetAgent(ctx, job.AgentName); err == nil {
				jobCtx = withSelectedAgent(jobCtx, selected)
			}
		}
		_, _, runErr := runPromptCore(jobCtx, st, live, agents, ledger, job.SessionID, job.CWD, job.Prompt, job.Mode)
		hooks.Load(job.CWD).OnComplete(context.WithoutCancel(jobCtx), job.ID, job.SessionID, completionStatus(jobCtx, runErr))
		status, msg := jobStatusFor(runErr)
		finishErr := finishQueuedJob(ctx, ledger, job.ID, status, msg)
		releaseSlot()
		if releaseRun != nil {
			releaseRun()
		}
		if finishErr != nil {
			return n, finishErr
		}
		n++
	}
}
