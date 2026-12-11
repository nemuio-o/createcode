package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/nemuio-o/createcode/internal/agent"
	"github.com/nemuio-o/createcode/internal/approval"
	"github.com/nemuio-o/createcode/internal/provider"
	"github.com/nemuio-o/createcode/internal/run"
	"github.com/nemuio-o/createcode/internal/session"
	"github.com/nemuio-o/createcode/internal/tool"
)

func newTestServer(t *testing.T, max int, wait time.Duration) *server {
	t.Helper()
	return newTestServerAt(t, filepath.Join(t.TempDir(), "serve.db"), max, wait)
}

func newTestServerAt(t *testing.T, dbPath string, max int, wait time.Duration) *server {
	t.Helper()
	st, err := session.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	ledger, err := run.New(st.DB())
	if err != nil {
		t.Fatal(err)
	}
	s := newServer(st, "", ledger, max, wait)
	s.tempWorkspaceRoot = filepath.Join(t.TempDir(), "temporary-workspaces")
	t.Cleanup(func() { s.terminals.Close() })
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := s.waitAsyncRuns(ctx); err != nil {
			t.Error("asynchronous runs did not finish before test storage cleanup")
		}
	})
	return s
}

func TestServeInject(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	sess, err := s.st.CreateSession(context.Background(), "inject", t.TempDir(), "model")
	if err != nil {
		t.Fatal(err)
	}
	runID, _, err := s.ledger.Begin(context.Background(), sess)
	if err != nil {
		t.Fatal(err)
	}
	body, err := json.Marshal(injectRequest{Session: sess, RunID: runID, Text: "please also do Y"})
	if err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	s.handleInject(rec, httptest.NewRequest(http.MethodPost, "/inject", strings.NewReader(string(body))))
	if rec.Code != http.StatusConflict {
		t.Fatalf("expected 409 without a live run, got %d", rec.Code)
	}

	ag := agent.New(nil, "m", "", nil, nil)
	s.agents.add(sess, ag)
	s.live.Add(runID, sess, func() {})
	defer s.live.Remove(runID)
	rec = httptest.NewRecorder()
	s.handleInject(rec, httptest.NewRequest(http.MethodPost, "/inject", strings.NewReader(string(body))))
	if rec.Code != http.StatusConflict {
		t.Fatalf("expected 409 without a running Agent, got %d: %s", rec.Code, rec.Body.String())
	}
}

func TestServeCancel(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	ctx, cancel := context.WithCancel(context.Background())
	s.live.Add("run_1", "ses_1", cancel)
	rec := httptest.NewRecorder()
	s.handleCancel(rec, httptest.NewRequest(http.MethodPost, "/cancel", strings.NewReader(`{"session":"ses_1"}`)))
	if rec.Code != http.StatusOK {
		t.Fatalf("cancel status = %d", rec.Code)
	}
	if ctx.Err() == nil {
		t.Fatal("the run context should have been cancelled")
	}
	rec = httptest.NewRecorder()
	s.handleCancel(rec, httptest.NewRequest(http.MethodPost, "/cancel", strings.NewReader(`{"runID":"nope"}`)))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("unknown run status = %d, want 404", rec.Code)
	}
}

var idemSeq int64

// postIdem posts JSON with a unique Idempotency-Key (required on mutating POSTs).
func postIdem(t *testing.T, url, body string) (*http.Response, error) {
	t.Helper()
	req, _ := http.NewRequest(http.MethodPost, url, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Idempotency-Key", "test-key-"+strconv.FormatInt(atomic.AddInt64(&idemSeq, 1), 10))
	return http.DefaultClient.Do(req)
}

func TestServeStatus(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	if _, err := s.ledger.EnqueueJob(context.Background(), "ses_1", "p", "plan", ""); err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	s.handleStatus(rec, httptest.NewRequest(http.MethodGet, "/status", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
	var out struct {
		Runs []run.Run `json:"runs"`
		Jobs []run.Job `json:"jobs"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if len(out.Jobs) != 1 || out.Jobs[0].Status != run.JobQueued {
		t.Fatalf("jobs = %+v", out.Jobs)
	}
}

func TestServeConcurrencyLimit(t *testing.T) {
	s := newTestServer(t, 1, 50*time.Millisecond)
	release := make(chan struct{})
	started := make(chan struct{}, 1)
	s.runFn = func(ctx context.Context, live *run.LiveRegistry, agents *agentRegistry, sessionID, cwd, prompt, mode string) (string, string, error) {
		select {
		case started <- struct{}{}:
		default:
		}
		<-release
		return "ses_1", "ok", nil
	}
	ts := httptest.NewServer(s.handler())
	defer ts.Close()

	first := make(chan struct{})
	go func() {
		resp, err := postIdem(t, ts.URL+"/api/v1/prompt", `{"prompt":"a"}`)
		if err == nil {
			resp.Body.Close()
		}
		close(first)
	}()
	<-started
	resp, err := postIdem(t, ts.URL+"/api/v1/prompt", `{"prompt":"b"}`)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("second prompt status = %d, want 503", resp.StatusCode)
	}
	close(release)
	<-first
}

func TestServePromptPassesValidatedEffortToExecution(t *testing.T) {
	s := newTestServer(t, 1, time.Second)
	got := make(chan string, 1)
	s.runFn = func(ctx context.Context, _ *run.LiveRegistry, _ *agentRegistry, sessionID, _, _, _ string) (string, string, error) {
		got <- promptEffort(ctx)
		return sessionID, "ok", nil
	}
	ts := httptest.NewServer(s.handler())
	defer ts.Close()

	resp, err := postIdem(t, ts.URL+"/api/v1/prompt", `{"prompt":"check","mode":"plan","effort":"high","async":true}`)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusAccepted {
		t.Fatalf("status = %d, want 202", resp.StatusCode)
	}
	select {
	case value := <-got:
		if value != "high" {
			t.Fatalf("execution effort = %q, want high", value)
		}
	case <-time.After(time.Second):
		t.Fatal("asynchronous execution did not receive effort")
	}
}

func TestServePromptPassesEffortOnSynchronousExecution(t *testing.T) {
	s := newTestServer(t, 1, time.Second)
	got := make(chan string, 1)
	s.runFn = func(ctx context.Context, _ *run.LiveRegistry, _ *agentRegistry, sessionID, _, _, _ string) (string, string, error) {
		got <- promptEffort(ctx)
		return sessionID, "ok", nil
	}
	ts := httptest.NewServer(s.handler())
	defer ts.Close()

	resp, err := postIdem(t, ts.URL+"/api/v1/prompt", `{"prompt":"check","effort":"medium"}`)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
	select {
	case value := <-got:
		if value != "medium" {
			t.Fatalf("synchronous execution effort = %q, want medium", value)
		}
	default:
		t.Fatal("synchronous execution did not receive effort")
	}
}

func TestServePromptAutoEffortStaysEmpty(t *testing.T) {
	s := newTestServer(t, 1, time.Second)
	got := make(chan string, 1)
	s.runFn = func(ctx context.Context, _ *run.LiveRegistry, _ *agentRegistry, sessionID, _, _, _ string) (string, string, error) {
		got <- promptEffort(ctx)
		return sessionID, "ok", nil
	}
	ts := httptest.NewServer(s.handler())
	defer ts.Close()

	resp, err := postIdem(t, ts.URL+"/api/v1/prompt", `{"prompt":"check","effort":""}`)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
	select {
	case value := <-got:
		if value != "" {
			t.Fatalf("auto effort = %q, want empty so the provider default applies", value)
		}
	default:
		t.Fatal("execution did not receive the auto effort value")
	}
}

func TestServePromptRejectsUnknownEffort(t *testing.T) {
	s := newTestServer(t, 1, time.Second)
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/prompt", strings.NewReader(`{"prompt":"check","effort":"extreme"}`))
	req.Header.Set("Idempotency-Key", "effort-test")
	s.handlePrompt(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", rec.Code)
	}
}

func TestServeCancelPersistsCancelledJob(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	started := make(chan struct{})
	s.runFn = func(ctx context.Context, live *run.LiveRegistry, agents *agentRegistry, sessionID, cwd, prompt, mode string) (string, string, error) {
		runCtx, cancel := context.WithCancel(ctx)
		live.Add("run_1", "ses_1", cancel)
		close(started)
		<-runCtx.Done()
		return "ses_1", "", runCtx.Err()
	}
	ts := httptest.NewServer(s.handler())
	defer ts.Close()

	done := make(chan struct{})
	go func() {
		resp, err := postIdem(t, ts.URL+"/api/v1/prompt", `{"prompt":"a"}`)
		if err == nil {
			resp.Body.Close()
		}
		close(done)
	}()
	<-started
	resp, err := http.Post(ts.URL+"/api/v1/cancel", "application/json", strings.NewReader(`{"session":"ses_1"}`))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	<-done

	jobs, err := s.ledger.ListJobs(context.Background(), "")
	if err != nil || len(jobs) != 1 {
		t.Fatalf("jobs = %+v, err = %v", jobs, err)
	}
	if jobs[0].Status != run.JobCancelled {
		t.Fatalf("job status = %q, want cancelled", jobs[0].Status)
	}
}

func TestServePromptMissingConfig(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	t.Setenv("CREATECODE_USER_CONFIG", filepath.Join(t.TempDir(), "config"))
	t.Setenv("CREATECODE_SECRETS", filepath.Join(t.TempDir(), "secrets.json"))
	t.Setenv("CREATECODE_API_KEY", "")
	t.Setenv("COMMANDCODE_API_KEY", "")
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/prompt", strings.NewReader(`{"prompt":"p"}`))
	req.Header.Set("Idempotency-Key", "k")
	s.handlePrompt(rec, req)
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("missing config status = %d, want 500", rec.Code)
	}
}

func TestServePromptInvalidCwd(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	t.Setenv("CREATECODE_API_KEY", "test-key")
	// A regular file cannot be used as the workspace root.
	f := filepath.Join(t.TempDir(), "afile")
	if err := os.WriteFile(f, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	body, _ := json.Marshal(map[string]string{"prompt": "p", "cwd": f})
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/prompt", strings.NewReader(string(body)))
	req.Header.Set("Idempotency-Key", "k")
	s.handlePrompt(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("invalid cwd status = %d, want 400", rec.Code)
	}
}

func TestTemporaryWorkspaceSubdirectoryCannotBePromptedWithoutOwnerSession(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	root := filepath.Join(t.TempDir(), "managed")
	owner, err := s.st.CreateTemporarySession(t.Context(), "prompt-subdir-owner", "request-owner", root, "owner", "model", "")
	if err != nil {
		t.Fatal(err)
	}
	inside := filepath.Join(owner.CWD, "src")
	if err := os.MkdirAll(inside, 0700); err != nil {
		t.Fatal(err)
	}
	other, err := s.st.CreateSession(t.Context(), "other", filepath.Join(t.TempDir(), "ordinary"), "model")
	if err != nil {
		t.Fatal(err)
	}
	var executed atomic.Int32
	s.runFn = func(_ context.Context, _ *run.LiveRegistry, _ *agentRegistry, _, _, _, _ string) (string, string, error) {
		executed.Add(1)
		return "", "ok", nil
	}
	for _, tc := range []struct {
		name      string
		cwd       string
		sessionID string
	}{
		{name: "different session at root", cwd: owner.CWD, sessionID: other},
		{name: "missing session at root", cwd: owner.CWD},
		{name: "different session in subdirectory", cwd: inside, sessionID: other},
		{name: "missing session in subdirectory", cwd: inside},
		{name: "owner cannot widen to subdirectory", cwd: inside, sessionID: owner.ID},
	} {
		t.Run(tc.name, func(t *testing.T) {
			body, err := json.Marshal(map[string]any{"sessionID": tc.sessionID, "cwd": tc.cwd, "prompt": "inspect this workspace", "mode": "ask"})
			if err != nil {
				t.Fatal(err)
			}
			req := httptest.NewRequest(http.MethodPost, "/api/v1/prompt", strings.NewReader(string(body)))
			req.Header.Set("Idempotency-Key", "prompt-subdir-"+tc.name)
			rec := httptest.NewRecorder()
			s.handlePrompt(rec, req)
			if rec.Code != http.StatusConflict {
				t.Fatalf("prompt in another session's temporary subdirectory = %d, want 409: %s", rec.Code, rec.Body.String())
			}
		})
	}
	body, err := json.Marshal(map[string]any{"sessionID": owner.ID, "cwd": owner.CWD, "prompt": "run at assigned root", "mode": "ask"})
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, "/api/v1/prompt", strings.NewReader(string(body)))
	req.Header.Set("Idempotency-Key", "prompt-subdir-owner-root")
	rec := httptest.NewRecorder()
	s.handlePrompt(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("owner prompt at assigned root = %d, want 200: %s", rec.Code, rec.Body.String())
	}
	if executed.Load() != 1 {
		t.Fatalf("prompt executor was invoked %d times; want only the owner root request", executed.Load())
	}
}

type strategySequenceCompleter struct {
	calls int
}

func (c *strategySequenceCompleter) Chat(_ context.Context, _ string, _ []provider.Message, _ []provider.Tool) (*provider.ChatResponse, error) {
	c.calls++
	message := provider.Message{Role: provider.RoleAssistant}
	if c.calls <= 26 {
		message.ToolCalls = []provider.ToolCall{{
			ID:   "probe-" + strconv.Itoa(c.calls),
			Type: "function",
			Function: provider.FunctionCall{
				Name:      "strategy_probe",
				Arguments: "{}",
			},
		}}
	} else {
		message.Content = "done"
	}
	return &provider.ChatResponse{Choices: []provider.Choice{{Message: message}}}, nil
}

type strategyProbeTool struct{}

func (strategyProbeTool) Name() string        { return "strategy_probe" }
func (strategyProbeTool) Description() string { return "probe task strategy" }
func (strategyProbeTool) Parameters() json.RawMessage {
	return json.RawMessage(`{"type":"object","properties":{}}`)
}
func (strategyProbeTool) RequiresApproval() bool { return false }
func (strategyProbeTool) Run(context.Context, json.RawMessage) (tool.Result, error) {
	return tool.Result{Output: "ok"}, nil
}

func TestApplyPromptStrategyLetsLargeMigrationPassDefaultStepLimit(t *testing.T) {
	completer := &strategySequenceCompleter{}
	ag := agent.New(completer, "model", "", tool.NewRegistry(strategyProbeTool{}), approval.Auto{})
	prompt := "OpenCodeの起動原因を調べてv1からv2へ移行する"
	applyPromptStrategy(ag, prompt, 0)

	reply, err := ag.Run(context.Background(), prompt)
	if err != nil || reply != "done" {
		t.Fatalf("reply=%q err=%v", reply, err)
	}
	if completer.calls != 27 {
		t.Fatalf("provider calls=%d, want 27 for 26 tool steps and final reply", completer.calls)
	}
}

func TestApplyPromptStrategyPreservesConfiguredStepBudget(t *testing.T) {
	completer := &strategySequenceCompleter{}
	ag := agent.New(completer, "model", "", tool.NewRegistry(strategyProbeTool{}), approval.Auto{})
	prompt := "OpenCodeの起動原因を調べてv1からv2へ移行する"
	applyPromptStrategy(ag, prompt, 2)

	_, err := ag.Run(context.Background(), prompt)
	if err == nil || !strings.Contains(err.Error(), "exceeded 2 agent turns") {
		t.Fatalf("error=%v, want configured two-step limit", err)
	}
	if completer.calls != 2 {
		t.Fatalf("provider calls=%d, want configured limit 2", completer.calls)
	}
}
