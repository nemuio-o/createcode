package server

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/nemuio-o/createcode/internal/approval"
	"github.com/nemuio-o/createcode/internal/checkpoint"
	"github.com/nemuio-o/createcode/internal/provider"
	"github.com/nemuio-o/createcode/internal/run"
	"github.com/nemuio-o/createcode/internal/tool"
)

func TestDesktopBrowserHarness(t *testing.T) {
	if os.Getenv("CREATECODE_UI_SMOKE") != "1" {
		t.Skip("opt-in local browser verification server")
	}
	ensureIsolatedProfile(t)
	s := newTestServer(t, 4, time.Second)
	s.token = smokeControlToken
	dir := t.TempDir()
	s.tempWorkspaceRoot = filepath.Join(dir, "private-workspaces")
	git := func(args ...string) {
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		if output, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("fixture git: %v %s", err, output)
		}
	}
	git("init")
	git("config", "user.name", "Local validation")
	git("config", "user.email", "validation@example.invalid")
	if err := os.WriteFile(filepath.Join(dir, "example.go"), []byte("package example\n\nfunc Message() string {\n\treturn \"original\"\n}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	commentFile := filepath.Join(dir, "review.go")
	if err := os.WriteFile(commentFile, []byte("package review\n\nfunc Value() string {\n\treturn \"base\"\n}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	git("add", "example.go", "review.go")
	git("commit", "-m", "Local validation fixture")
	branchCommand := exec.Command("git", "branch", "--show-current")
	branchCommand.Dir = dir
	branchOutput, err := branchCommand.Output()
	if err != nil {
		t.Fatalf("fixture current branch: %v", err)
	}
	baseBranch := strings.TrimSpace(string(branchOutput))
	git("checkout", "-b", "conflict-target")
	if err := os.WriteFile(commentFile, []byte("package review\n\nfunc Value() string {\n\treturn \"target\"\n}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	git("add", "review.go")
	git("commit", "-m", "Conflicting target branch")
	git("checkout", baseBranch)
	if err := os.WriteFile(commentFile, []byte("package review\n\nfunc Value() string {\n\treturn \"changed\"\n}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	commentSessionID, err := s.st.CreateProjectSession(context.Background(), "DC-01 and GT-01 native validation", dir, "deepseek/deepseek-v4.1-flash")
	if err != nil {
		t.Fatal(err)
	}
	// Seed a real, isolated checkpoint difference so browser acceptance can
	// exercise preview, stale-revision rejection, and explicit restore.
	restoreFileBefore := []byte("package example\n\nfunc Message() string {\n\treturn \"original\"\n}\n")
	checkpointStore, err := checkpoint.New(s.st.DB())
	if err != nil {
		t.Fatal(err)
	}
	if err := checkpointStore.SaveOpAtRoot(context.Background(), commentSessionID, dir, "example.go", true, restoreFileBefore, "", "browser-restore-fixture"); err != nil {
		t.Fatalf("seed browser restore checkpoint: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "example.go"), []byte("package example\n\nfunc Message() string {\n\treturn \"changed-before-restore\"\n}\n"), 0o644); err != nil {
		t.Fatalf("seed browser restore current file: %v", err)
	}
	approvalArgs := map[string]string{
		"allow":   `{"command":"echo approved>>production-approval-allow-marker.txt","timeout_ms":5000}`,
		"deny":    `{"command":"echo denied>>production-approval-deny-marker.txt","timeout_ms":5000}`,
		"cancel":  `{"command":"echo cancelled>>production-approval-cancel-marker.txt","timeout_ms":5000}`,
		"unknown": `{"command":"echo verified>>production-approval-unknown-marker.txt","timeout_ms":5000}`,
		"always":  `{"command":"echo always>>production-approval-always-marker.txt","timeout_ms":5000}`,
	}
	approvalProvider := startFakeProvider(t, func(_ int, request provider.ChatRequest) provider.ChatResponse {
		if len(request.Messages) == 0 {
			return chatText("The local approval decision was applied.")
		}
		last := request.Messages[len(request.Messages)-1]
		if last.Role != provider.RoleUser {
			return chatText("The local approval decision was applied.")
		}
		kind, toolCallID := "", ""
		switch {
		case strings.Contains(last.Content, "[production approval allow]"):
			kind, toolCallID = "allow", "production-approval-allow"
		case strings.Contains(last.Content, "[production approval deny]"):
			kind, toolCallID = "deny", "production-approval-deny"
		case strings.Contains(last.Content, "[production approval cancel]"):
			kind, toolCallID = "cancel", "production-approval-cancel"
		case strings.Contains(last.Content, "[production approval unknown]"):
			kind, toolCallID = "unknown", "production-approval-unknown"
		case strings.Contains(last.Content, "[production approval always"):
			kind, toolCallID = "always", "production-approval-always"
		default:
			return chatText("No production approval tool was requested.")
		}
		return provider.ChatResponse{Choices: []provider.Choice{{Message: provider.Message{
			Role: provider.RoleAssistant,
			ToolCalls: []provider.ToolCall{{ID: toolCallID, Type: "function", Function: provider.FunctionCall{
				Name: "bash", Arguments: approvalArgs[kind],
			}}},
		}}}}
	})
	t.Setenv("CREATECODE_BASE_URL", approvalProvider.baseURL)
	t.Setenv("CREATECODE_API_KEY", "synthetic-ui-validation-key")
	t.Setenv("CREATECODE_API_KEYS", "")
	smokeModel := strings.TrimSpace(os.Getenv("CREATECODE_UI_SMOKE_MODEL"))
	if smokeModel == "" {
		smokeModel = "synthetic-approval-model"
	}
	t.Setenv("CREATECODE_MODEL", smokeModel)
	t.Setenv("CREATECODE_USER_CONFIG", filepath.Join(dir, "missing-user-config"))
	t.Setenv("CREATECODE_PROFILE", "")
	t.Setenv("CREATECODE_RETRIES", "0")
	t.Setenv("CREATECODE_COMPACT", "0")
	t.Setenv("CREATECODE_APPROVAL_MODE", "ask")
	t.Setenv("CREATECODE_APPROVAL_TIMEOUT", "2m")
	approvalSessionID, err := s.st.CreateProjectSession(context.Background(), "Production Build approval acceptance", dir, "synthetic-approval-model")
	if err != nil {
		t.Fatal(err)
	}
	var commentResponses atomic.Int32
	s.runFn = func(ctx context.Context, live *run.LiveRegistry, agents *agentRegistry, id, cwd, prompt, mode string) (string, string, error) {
		filePath := filepath.Join(cwd, "example.go")
		if _, err := os.Stat(filePath); errors.Is(err, os.ErrNotExist) {
			content := "package example\n\nfunc Message() string {\n\treturn \"original\"\n}\n"
			if err := os.WriteFile(filePath, []byte(content), 0o644); err != nil {
				return id, "", err
			}
		}
		if value := os.Getenv("CREATECODE_UI_SMOKE_DELAY"); value != "" {
			if delay, err := time.ParseDuration(value); err == nil && delay > 0 {
				timer := time.NewTimer(delay)
				defer timer.Stop()
				select {
				case <-ctx.Done():
					return id, "", ctx.Err()
				case <-timer.C:
				}
			}
		}
		reply := "Local validation completed. No external AI provider was contacted."
		if strings.Contains(prompt, "[ED-01 synthetic file edit]") {
			// Test-only fake AI action used by the isolated Editor conflict acceptance run.
			content := "package example\n\nfunc Message() string {\n\treturn \"remote\"\n}\n"
			if err := os.WriteFile(filepath.Join(cwd, "example.go"), []byte(content), 0o644); err != nil {
				return id, "", err
			}
		}
		if strings.HasPrefix(prompt, "Review comment #") && commentResponses.Add(1) == 1 {
			return id, "", errors.New("synthetic first comment response failure")
		}
		messages := []provider.Message{{Role: provider.RoleAssistant, Content: reply}}
		if ctx.Value(persistedPromptKey{}) != true {
			messages = append([]provider.Message{{Role: provider.RoleUser, Content: prompt}}, messages...)
		}
		if err := s.st.AppendMessages(ctx, id, messages); err != nil {
			return id, "", err
		}
		s.emitSession(id, "token", map[string]string{"content": reply})
		return id, reply, nil
	}
	smokeRunFn := s.runFn
	listenAddress := strings.TrimSpace(os.Getenv("CREATECODE_UI_SMOKE_ADDR"))
	if listenAddress == "" {
		listenAddress = "127.0.0.1:18092"
	}
	listener, err := net.Listen("tcp", listenAddress)
	if err != nil {
		t.Fatal(err)
	}
	completion := make(chan struct{}, 1)
	var traceMu sync.Mutex
	var inputTrace []smokeTerminalInputTrace
	var dropNextInput atomic.Bool
	eventControl := newSmokeEventControl()
	mux := http.NewServeMux()
	mux.HandleFunc("/__smoke/use-production-runner", func(w http.ResponseWriter, r *http.Request) {
		if !authorizeSmokeControlMethod(w, r, http.MethodPost) {
			return
		}
		if active := s.live.Active(); len(active) > 0 {
			writeProblem(w, http.StatusConflict, "runner change rejected", "wait for active Runs to finish before changing the validation runner")
			return
		}
		s.runFn = nil
		writeJSON(w, http.StatusOK, map[string]string{"runner": "production core with loopback fake provider"})
	})
	mux.HandleFunc("/__smoke/use-smoke-runner", func(w http.ResponseWriter, r *http.Request) {
		if !authorizeSmokeControlMethod(w, r, http.MethodPost) {
			return
		}
		if active := s.live.Active(); len(active) > 0 {
			writeProblem(w, http.StatusConflict, "runner change rejected", "wait for active Runs to finish before changing the validation runner")
			return
		}
		s.runFn = smokeRunFn
		writeJSON(w, http.StatusOK, map[string]string{"runner": "deterministic smoke fixture"})
	})
	api := s.handler()
	mux.Handle("/", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if eventControl.serveAPI(w, r, api) {
			return
		}
		if r.Method != http.MethodPost || !strings.HasPrefix(r.URL.Path, "/api/v1/terminals/") || !strings.HasSuffix(r.URL.Path, "/input") {
			api.ServeHTTP(w, r)
			return
		}
		requestBody, err := io.ReadAll(r.Body)
		if err != nil {
			http.Error(w, "could not inspect test request", http.StatusBadRequest)
			return
		}
		_ = r.Body.Close()
		r.Body = io.NopCloser(bytes.NewReader(requestBody))
		var input struct {
			Text string `json:"text"`
		}
		_ = json.Unmarshal(requestBody, &input)
		buffered := newSmokeResponseBuffer()
		api.ServeHTTP(buffered, r)
		status := buffered.status
		if status == 0 {
			status = http.StatusOK
		}
		key := r.Header.Get("Idempotency-Key")
		trace := smokeTerminalInputTrace{
			TerminalID: strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/api/v1/terminals/"), "/input"),
			Key:        key,
			TextBytes:  len(input.Text),
			TextSHA256: func() string { sum := sha256.Sum256([]byte(input.Text)); return hex.EncodeToString(sum[:]) }(),
			HTTPStatus: status, IdempotentReplay: buffered.header.Get("Idempotent-Replay") == "true",
		}
		if key != "" && s.ledger != nil {
			scope := s.idempotencyScope(r, r.URL.Path)
			if record, err := s.ledger.IdemGet(r.Context(), scope, key, time.Now().UnixMilli()); err == nil && record != nil {
				trace.IdempotencyStatus = record.Status
			}
		}
		if dropNextInput.CompareAndSwap(true, false) {
			trace.ClientResponseDropped = true
		} else {
			for name, values := range buffered.header {
				w.Header()[name] = append([]string(nil), values...)
			}
			w.WriteHeader(status)
			_, _ = w.Write(buffered.body.Bytes())
		}
		traceMu.Lock()
		inputTrace = append(inputTrace, trace)
		traceMu.Unlock()
		if trace.ClientResponseDropped {
			if hijacker, ok := w.(http.Hijacker); ok {
				connection, _, err := hijacker.Hijack()
				if err == nil {
					_ = connection.Close()
				}
			}
		}
	}))
	mux.HandleFunc("/__smoke/input-trace", func(w http.ResponseWriter, r *http.Request) {
		if !authorizeSmokeControlMethod(w, r, http.MethodGet) {
			return
		}
		traceMu.Lock()
		defer traceMu.Unlock()
		writeJSON(w, http.StatusOK, inputTrace)
	})
	mux.HandleFunc("/__smoke/pause-history", func(w http.ResponseWriter, r *http.Request) {
		if !authorizeSmokeControlMethod(w, r, http.MethodPost) {
			return
		}
		eventControl.pauseHistory()
		writeJSON(w, http.StatusOK, map[string]any{"paused": true})
	})
	mux.HandleFunc("/__smoke/resume-history", func(w http.ResponseWriter, r *http.Request) {
		if !authorizeSmokeControlMethod(w, r, http.MethodPost) {
			return
		}
		eventControl.resumeHistory()
		writeJSON(w, http.StatusOK, map[string]any{"paused": false})
	})
	mux.HandleFunc("/__smoke/interrupt-events", func(w http.ResponseWriter, r *http.Request) {
		if !authorizeSmokeControlMethod(w, r, http.MethodPost) {
			return
		}
		dropped := eventControl.interruptEvents()
		writeJSON(w, http.StatusOK, map[string]any{"paused": true, "dropped": dropped})
	})
	mux.HandleFunc("/__smoke/resume-events", func(w http.ResponseWriter, r *http.Request) {
		if !authorizeSmokeControlMethod(w, r, http.MethodPost) {
			return
		}
		eventControl.resumeEvents()
		writeJSON(w, http.StatusOK, map[string]any{"paused": false})
	})
	mux.HandleFunc("/__smoke/event-status", func(w http.ResponseWriter, r *http.Request) {
		if !authorizeSmokeControlMethod(w, r, http.MethodGet) {
			return
		}
		writeJSON(w, http.StatusOK, eventControl.snapshot())
	})
	mux.HandleFunc("/__smoke/drop-next-input-response", func(w http.ResponseWriter, r *http.Request) {
		if !authorizeSmokeControlMethod(w, r, http.MethodPost) {
			return
		}
		dropNextInput.Store(true)
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("/__smoke/create-resumable-run", func(w http.ResponseWriter, r *http.Request) {
		if !authorizeSmokeControlMethod(w, r, http.MethodPost) {
			return
		}
		ctx := r.Context()
		runID, err := s.ledger.AdmitRunWithAgent(ctx, commentSessionID, "bounded goal browser fixture", "plan", dir, "", "", "", "")
		if err != nil {
			writeProblem(w, http.StatusInternalServerError, "fixture setup failed", "could not admit the bounded goal fixture")
			return
		}
		leaseID, err := s.ledger.Adopt(ctx, runID)
		if err != nil {
			writeProblem(w, http.StatusInternalServerError, "fixture setup failed", "could not adopt the bounded goal fixture")
			return
		}
		if err := s.ledger.SetRunPlanOwned(ctx, runID, leaseID, "Complete the isolated browser resume check", fileExistsCommand("example.go"), 1); err != nil {
			writeProblem(w, http.StatusInternalServerError, "fixture setup failed", "could not record the bounded goal fixture")
			return
		}
		if err := s.ledger.SetRunProgressOwned(ctx, runID, leaseID, 1, stopMaxTurns); err != nil {
			writeProblem(w, http.StatusInternalServerError, "fixture setup failed", "could not record the bounded goal stop")
			return
		}
		if err := s.ledger.FinishOwned(ctx, runID, leaseID, run.StatusFailed); err != nil {
			writeProblem(w, http.StatusInternalServerError, "fixture setup failed", "could not finish the bounded goal fixture")
			return
		}
		writeJSON(w, http.StatusCreated, map[string]string{"runID": runID, "sessionID": commentSessionID, "status": run.StatusFailed, "stopReason": stopMaxTurns})
	})
	type shellApprovalFixture struct {
		marker string
		done   chan struct{}
		err    string
	}
	var shellApprovalMu sync.Mutex
	shellApprovalFixtures := make(map[string]*shellApprovalFixture)
	mux.HandleFunc("/__smoke/request-shell-approval", func(w http.ResponseWriter, r *http.Request) {
		if !authorizeSmokeControlMethod(w, r, http.MethodPost) {
			return
		}
		var body struct {
			Kind string `json:"kind"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024)).Decode(&body); err != nil {
			writeProblem(w, http.StatusBadRequest, "invalid request", "provide kind allow or deny")
			return
		}
		marker, command := "", ""
		switch body.Kind {
		case "deny":
			marker, command = "approval-denied-marker.txt", "echo denied>approval-denied-marker.txt"
		case "allow":
			marker, command = "approval-allowed-marker.txt", "echo allowed>approval-allowed-marker.txt"
		default:
			writeProblem(w, http.StatusBadRequest, "invalid request", "provide kind allow or deny")
			return
		}
		args, err := json.Marshal(map[string]string{"command": command})
		if err != nil {
			writeProblem(w, http.StatusInternalServerError, "approval setup failed", "could not encode the shell fixture")
			return
		}
		backend := approvalBackend{st: s.st, runID: "ui-shell-approval-fixture", session: commentSessionID}
		id, err := backend.RequestWithReason(r.Context(), "bash", string(args), approval.ReasonToolRequiresApproval)
		if err != nil {
			writeProblem(w, http.StatusInternalServerError, "approval setup failed", "could not create a shell approval fixture")
			return
		}
		fixture := &shellApprovalFixture{marker: marker, done: make(chan struct{})}
		shellApprovalMu.Lock()
		shellApprovalFixtures[id] = fixture
		shellApprovalMu.Unlock()
		go func() {
			defer close(fixture.done)
			deadline := time.NewTimer(2 * time.Minute)
			defer deadline.Stop()
			for {
				status, err := backend.Status(context.Background(), id)
				if err != nil {
					fixture.err = "could not read the approval decision"
					return
				}
				switch status {
				case approval.StatusApproved:
					workspace, err := tool.NewWorkspace(dir)
					if err == nil {
						var result tool.Result
						result, err = (tool.BashTool{WS: workspace}).Run(context.Background(), args)
						if err == nil && result.IsError {
							err = errors.New("approved marker command failed")
						}
					}
					if err != nil {
						fixture.err = "approved shell command did not complete"
					}
					return
				case approval.StatusDenied, approval.StatusExpired:
					return
				}
				select {
				case <-deadline.C:
					fixture.err = "approval decision timed out"
					return
				case <-time.After(25 * time.Millisecond):
				}
			}
		}()
		writeJSON(w, http.StatusCreated, map[string]string{"id": id})
	})
	mux.HandleFunc("/__smoke/shell-approval-result", func(w http.ResponseWriter, r *http.Request) {
		if !authorizeSmokeControlMethod(w, r, http.MethodGet) {
			return
		}
		id := r.URL.Query().Get("id")
		shellApprovalMu.Lock()
		fixture := shellApprovalFixtures[id]
		shellApprovalMu.Unlock()
		if fixture == nil {
			writeProblem(w, http.StatusNotFound, "not found", "no shell approval fixture has that id")
			return
		}
		approvalRecord, err := s.st.GetApproval(r.Context(), id)
		if err != nil || approvalRecord == nil {
			writeProblem(w, http.StatusNotFound, "not found", "no shell approval fixture has that id")
			return
		}
		finished := false
		runError := ""
		select {
		case <-fixture.done:
			finished = true
			runError = fixture.err
		default:
		}
		_, statErr := os.Stat(filepath.Join(dir, fixture.marker))
		writeJSON(w, http.StatusOK, map[string]any{
			"approvalStatus":    approvalRecord.Status,
			"executionFinished": finished,
			"markerExists":      statErr == nil,
			"error":             runError,
		})
	})
	mux.HandleFunc("/__smoke/production-approval-provider", func(w http.ResponseWriter, r *http.Request) {
		if !authorizeSmokeControlMethod(w, r, http.MethodGet) {
			return
		}
		writeJSON(w, http.StatusOK, map[string]int{"requests": approvalProvider.count()})
	})
	mux.HandleFunc("/__smoke/complete", func(w http.ResponseWriter, r *http.Request) {
		if !authorizeSmokeControlMethod(w, r, http.MethodPost) {
			return
		}
		select {
		case completion <- struct{}{}:
		default:
		}
		w.WriteHeader(http.StatusNoContent)
	})
	ts := httptest.NewUnstartedServer(mux)
	ts.Listener = listener
	ts.Start()
	t.Cleanup(func() { shutdownSmokeServer(t, listener, ts, s) })
	t.Logf("Desktop validation server %s; isolated workspace %s; DC-01 session %s; production-approval session %s", ts.URL, dir, commentSessionID, approvalSessionID)
	t.Log("Authentication uses the disposable local UI validation token; no provider credentials are read")
	// Keep the opt-in browser-validation workspace available for a full work session,
	// while retaining a finite lifetime for abandoned local test processes.
	duration := 8 * time.Hour
	if value := os.Getenv("CREATECODE_UI_SMOKE_DURATION"); value != "" {
		if configured, err := time.ParseDuration(value); err == nil && configured > 0 {
			duration = configured
		}
	}
	t.Logf("Browser validation server duration %s", duration)
	t.Log("After completing browser scenarios, POST /__smoke/complete with the local validation token to finish")
	timer := time.NewTimer(duration)
	defer timer.Stop()
	select {
	case <-completion:
		t.Log("Browser validation explicitly completed")
	case <-timer.C:
		t.Fatal("browser validation timed out without explicit completion")
	}
}

const smokeControlToken = "local-ui-validation-only"

type smokeEventStatus struct {
	Paused        bool     `json:"paused"`
	HistoryPaused bool     `json:"historyPaused"`
	ActiveStreams int      `json:"activeStreams"`
	Cursors       []string `json:"cursors"`
}

type smokeEventControl struct {
	mu            sync.Mutex
	paused        bool
	historyPaused bool
	historyResume chan struct{}
	nextStreamID  uint64
	active        map[uint64]context.CancelFunc
	cursors       []string
}

func newSmokeEventControl() *smokeEventControl {
	return &smokeEventControl{active: make(map[uint64]context.CancelFunc)}
}

func authorizeSmokeControl(w http.ResponseWriter, r *http.Request) bool {
	if r.Header.Get("Authorization") != "Bearer "+smokeControlToken {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return false
	}
	return true
}

func authorizeSmokeControlMethod(w http.ResponseWriter, r *http.Request, method string) bool {
	if !authorizeSmokeControl(w, r) {
		return false
	}
	if r.Method != method {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return false
	}
	return true
}

// serveAPI adds deterministic SSE interruption and event-history hold controls
// around the real server handler. These routes exist only in the opt-in test
// harness and require its synthetic bearer token.
func (c *smokeEventControl) serveAPI(w http.ResponseWriter, r *http.Request, api http.Handler) bool {
	switch r.URL.Path {
	case "/api/v1/events":
		if r.Method != http.MethodGet {
			return false
		}
		c.mu.Lock()
		c.cursors = append(c.cursors, r.Header.Get("Last-Event-ID"))
		if c.paused {
			c.mu.Unlock()
			http.Error(w, "synthetic event stream interruption", http.StatusServiceUnavailable)
			return true
		}
		c.nextStreamID++
		streamID := c.nextStreamID
		streamCtx, cancel := context.WithCancel(r.Context())
		c.active[streamID] = cancel
		c.mu.Unlock()
		defer func() {
			cancel()
			c.mu.Lock()
			delete(c.active, streamID)
			c.mu.Unlock()
		}()
		api.ServeHTTP(w, r.WithContext(streamCtx))
		return true
	case "/api/v1/events/history":
		if r.Method != http.MethodGet {
			return false
		}
		c.mu.Lock()
		paused, resume := c.historyPaused, c.historyResume
		c.mu.Unlock()
		if paused {
			select {
			case <-r.Context().Done():
				return true
			case <-resume:
			}
		}
		api.ServeHTTP(w, r)
		return true
	default:
		return false
	}
}

func (c *smokeEventControl) pauseHistory() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.historyPaused {
		c.historyPaused = true
		c.historyResume = make(chan struct{})
	}
}

func (c *smokeEventControl) resumeHistory() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.historyPaused {
		c.historyPaused = false
		close(c.historyResume)
		c.historyResume = nil
	}
}

func (c *smokeEventControl) interruptEvents() int {
	c.mu.Lock()
	c.paused = true
	cancels := make([]context.CancelFunc, 0, len(c.active))
	for _, cancel := range c.active {
		cancels = append(cancels, cancel)
	}
	c.mu.Unlock()
	for _, cancel := range cancels {
		cancel()
	}
	return len(cancels)
}

func (c *smokeEventControl) resumeEvents() {
	c.mu.Lock()
	c.paused = false
	c.mu.Unlock()
}

func (c *smokeEventControl) snapshot() smokeEventStatus {
	c.mu.Lock()
	defer c.mu.Unlock()
	return smokeEventStatus{
		Paused:        c.paused,
		HistoryPaused: c.historyPaused,
		ActiveStreams: len(c.active),
		Cursors:       append([]string(nil), c.cursors...),
	}
}

func TestSmokeEventControlInterruptsSSEAndHoldsHistory(t *testing.T) {
	control := newSmokeEventControl()
	var streamCalls atomic.Int32
	var historyCalls atomic.Int32
	api := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/events":
			call := streamCalls.Add(1)
			w.Header().Set("Content-Type", "text/event-stream")
			w.WriteHeader(http.StatusOK)
			_, _ = io.WriteString(w, "id: "+strconv.Itoa(int(call))+"\nevent: fixture\ndata: {}\n\n")
			w.(http.Flusher).Flush()
			if call == 1 {
				<-r.Context().Done()
			}
		case "/api/v1/events/history":
			historyCalls.Add(1)
			w.WriteHeader(http.StatusOK)
			_, _ = io.WriteString(w, "history")
		default:
			http.NotFound(w, r)
		}
	})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !control.serveAPI(w, r, api) {
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	firstRequest, err := http.NewRequest(http.MethodGet, server.URL+"/api/v1/events", nil)
	if err != nil {
		t.Fatal(err)
	}
	firstResponse, err := server.Client().Do(firstRequest)
	if err != nil {
		t.Fatal(err)
	}
	reader := bufio.NewReader(firstResponse.Body)
	foundFirstID := false
	for {
		line, readErr := reader.ReadString('\n')
		if readErr != nil {
			t.Fatalf("read initial event: %v", readErr)
		}
		if strings.TrimSpace(line) == "id: 1" {
			foundFirstID = true
		}
		if strings.TrimSpace(line) == "" && foundFirstID {
			break
		}
	}
	if !foundFirstID {
		t.Fatal("initial SSE event id was not observed")
	}
	if dropped := control.interruptEvents(); dropped != 1 {
		t.Fatalf("interrupted streams = %d, want 1", dropped)
	}
	closed := make(chan error, 1)
	go func() {
		_, readErr := io.Copy(io.Discard, reader)
		closed <- readErr
	}()
	select {
	case readErr := <-closed:
		if readErr != nil {
			t.Fatalf("read interrupted stream: %v", readErr)
		}
	case <-time.After(time.Second):
		t.Fatal("interrupted SSE body remained open")
	}
	_ = firstResponse.Body.Close()

	pausedRequest, err := http.NewRequest(http.MethodGet, server.URL+"/api/v1/events", nil)
	if err != nil {
		t.Fatal(err)
	}
	pausedRequest.Header.Set("Last-Event-ID", "1")
	pausedResponse, err := server.Client().Do(pausedRequest)
	if err != nil {
		t.Fatal(err)
	}
	_ = pausedResponse.Body.Close()
	if pausedResponse.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("paused reconnect status = %d, want 503", pausedResponse.StatusCode)
	}
	control.resumeEvents()

	reconnectRequest, err := http.NewRequest(http.MethodGet, server.URL+"/api/v1/events", nil)
	if err != nil {
		t.Fatal(err)
	}
	reconnectRequest.Header.Set("Last-Event-ID", "1")
	reconnectResponse, err := server.Client().Do(reconnectRequest)
	if err != nil {
		t.Fatal(err)
	}
	reconnectBody, err := io.ReadAll(reconnectResponse.Body)
	_ = reconnectResponse.Body.Close()
	if err != nil {
		t.Fatal(err)
	}
	if reconnectResponse.StatusCode != http.StatusOK || !strings.Contains(string(reconnectBody), "id: 2") {
		t.Fatalf("resumed stream = status %d body %q, want resumed event", reconnectResponse.StatusCode, reconnectBody)
	}
	status := control.snapshot()
	if status.Paused || status.ActiveStreams != 0 || len(status.Cursors) != 3 || status.Cursors[1] != "1" || status.Cursors[2] != "1" {
		t.Fatalf("event control status = %+v, want reconnect cursors preserved", status)
	}

	control.pauseHistory()
	historyDone := make(chan *http.Response, 1)
	historyErr := make(chan error, 1)
	go func() {
		response, requestErr := server.Client().Get(server.URL + "/api/v1/events/history")
		if requestErr != nil {
			historyErr <- requestErr
			return
		}
		historyDone <- response
	}()
	select {
	case response := <-historyDone:
		_ = response.Body.Close()
		t.Fatal("history request completed while paused")
	case requestErr := <-historyErr:
		t.Fatalf("history request failed while paused: %v", requestErr)
	case <-time.After(25 * time.Millisecond):
	}
	if historyCalls.Load() != 0 {
		t.Fatalf("history handler calls while paused = %d, want 0", historyCalls.Load())
	}
	control.resumeHistory()
	select {
	case response := <-historyDone:
		body, readErr := io.ReadAll(response.Body)
		_ = response.Body.Close()
		if readErr != nil || response.StatusCode != http.StatusOK || string(body) != "history" {
			t.Fatalf("resumed history response = %d %q err=%v", response.StatusCode, body, readErr)
		}
	case requestErr := <-historyErr:
		t.Fatalf("resumed history request failed: %v", requestErr)
	case <-time.After(time.Second):
		t.Fatal("history request remained blocked after resume")
	}
}

type smokeTerminalInputTrace struct {
	TerminalID            string `json:"terminalID"`
	Key                   string `json:"key"`
	TextBytes             int    `json:"textBytes"`
	TextSHA256            string `json:"textSHA256"`
	HTTPStatus            int    `json:"httpStatus"`
	IdempotencyStatus     string `json:"idempotencyStatus"`
	IdempotentReplay      bool   `json:"idempotentReplay"`
	ClientResponseDropped bool   `json:"clientResponseDropped"`
}

type smokeResponseBuffer struct {
	header http.Header
	status int
	body   bytes.Buffer
}

func newSmokeResponseBuffer() *smokeResponseBuffer {
	return &smokeResponseBuffer{header: make(http.Header)}
}

func (w *smokeResponseBuffer) Header() http.Header { return w.header }

func (w *smokeResponseBuffer) WriteHeader(status int) {
	if w.status == 0 {
		w.status = status
	}
}

func (w *smokeResponseBuffer) Write(body []byte) (int, error) {
	if w.status == 0 {
		w.status = http.StatusOK
	}
	return w.body.Write(body)
}

func TestSmokeShutdownClosesActiveSSE(t *testing.T) {
	s := newTestServer(t, 4, time.Second)
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewUnstartedServer(s.handler())
	ts.Listener = listener
	ts.Start()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, ts.URL+"/api/v1/events?since=0", nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	readDone := make(chan error, 1)
	go func() {
		_, readErr := io.Copy(io.Discard, resp.Body)
		_ = resp.Body.Close()
		readDone <- readErr
	}()
	shutdownSmokeServer(t, listener, ts, s)
	select {
	case <-readDone:
	case <-time.After(2 * time.Second):
		t.Fatal("SSE response body remained blocked after smoke server shutdown")
	}
}

func shutdownSmokeServer(t *testing.T, listener net.Listener, ts *httptest.Server, s *server) {
	t.Helper()
	if err := listener.Close(); err != nil && !errors.Is(err, net.ErrClosed) {
		t.Errorf("close smoke listener: %v", err)
	}
	ts.CloseClientConnections()
	if err := s.terminals.Close(); err != nil {
		t.Errorf("close smoke terminals: %v", err)
	}
	closed := make(chan struct{})
	go func() {
		ts.Close()
		close(closed)
	}()
	select {
	case <-closed:
	case <-time.After(2 * time.Second):
		t.Errorf("HTTP test server did not close within 2s; active SSE handlers may remain")
	}
}
