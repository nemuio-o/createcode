package server

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/nemuio-o/createcode/internal/provider"
	"github.com/nemuio-o/createcode/internal/run"
)

func TestRunCancelEndpoint(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	ctx, cancel := context.WithCancel(context.Background())
	s.live.Add("run_1", "ses_1", cancel)
	ts := httptest.NewServer(s.handler())
	defer ts.Close()

	resp, err := http.Post(ts.URL+"/api/v1/runs/run_1/cancel", "application/json", nil)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("cancel = %d, want 200", resp.StatusCode)
	}
	if ctx.Err() == nil {
		t.Fatal("run context was not cancelled")
	}

	// A durable (non-live) run gets a stop request.
	id, _, err := s.ledger.Begin(context.Background(), "ses_1")
	if err != nil {
		t.Fatal(err)
	}
	resp, err = http.Post(ts.URL+"/api/v1/runs/"+id+"/cancel", "application/json", nil)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("durable cancel = %d, want 200", resp.StatusCode)
	}
	if requested, _ := s.ledger.StopRequested(context.Background(), id); !requested {
		t.Fatal("stop request not recorded")
	}

	// Unknown run is 404.
	resp, err = http.Post(ts.URL+"/api/v1/runs/run_missing/cancel", "application/json", nil)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("missing cancel = %d, want 404", resp.StatusCode)
	}
}

func TestRunCancelPendingAgentRun(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	id, err := s.ledger.AdmitRun(context.Background(), "ses_1", "prompt", "build", "", "", "", "")
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(s.handler())
	defer ts.Close()

	resp, err := http.Post(ts.URL+"/api/v1/runs/"+id+"/cancel", "application/json", nil)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("pending run cancel = %d, want 200", resp.StatusCode)
	}

	got, err := s.ledger.GetRun(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	if got == nil || got.Status != run.StatusCancelled || got.Error != "cancelled via API" || got.EndedAt == 0 {
		t.Fatalf("pending run after cancel = %+v", got)
	}
}

func TestServePromptAuditPassRecordsRunEvent(t *testing.T) {
	workspace := t.TempDir()
	fp := startFakeProvider(t, func(int, provider.ChatRequest) provider.ChatResponse { return chatText("done") })
	t.Setenv("CREATECODE_BASE_URL", fp.baseURL)
	t.Setenv("CREATECODE_API_KEY", "local-test")
	t.Setenv("CREATECODE_MODEL", "local")
	s := newTestServer(t, 1, time.Second)
	sessionID, err := s.st.CreateSession(context.Background(), "audit pass", workspace, "")
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(s.handler())
	defer ts.Close()
	body, _ := json.Marshal(map[string]any{
		"sessionID": sessionID,
		"cwd":       workspace,
		"prompt":    "work",
		"goal":      "finish the task",
		"done":      "exit 0",
		"auditCmd":  "exit 0",
		"maxTurns":  1,
	})
	resp, err := postIdem(t, ts.URL+"/api/v1/prompt", string(body))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		data, _ := io.ReadAll(resp.Body)
		t.Fatalf("status = %d, body=%s", resp.StatusCode, data)
	}
	runs, err := s.ledger.ListRunsBySession(context.Background(), sessionID, 10)
	if err != nil || len(runs) != 1 {
		t.Fatalf("runs = %+v, err = %v", runs, err)
	}
	events, err := s.st.EventsSince(context.Background(), sessionID, 0, 100)
	if err != nil {
		t.Fatal(err)
	}
	got := findAuditEvent(t, events)
	if !got.Passed || got.RunID != runs[0].ID || len(got.Checks) != 1 || got.Checks[0].Name != "audit-cmd-1" || !got.Checks[0].Passed {
		t.Fatalf("audit event = %+v (run %q)", got, runs[0].ID)
	}
	if runs[0].Status != run.StatusCompleted {
		t.Fatalf("run = %+v", runs[0])
	}
}

func TestServePromptAuditFailureBlocksCompletionAndRecordsEvent(t *testing.T) {
	workspace := t.TempDir()
	fp := startFakeProvider(t, func(int, provider.ChatRequest) provider.ChatResponse { return chatText("done") })
	t.Setenv("CREATECODE_BASE_URL", fp.baseURL)
	t.Setenv("CREATECODE_API_KEY", "local-test")
	t.Setenv("CREATECODE_MODEL", "local")
	s := newTestServer(t, 1, time.Second)
	sessionID, err := s.st.CreateSession(context.Background(), "audit fail", workspace, "")
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(s.handler())
	defer ts.Close()
	body, _ := json.Marshal(map[string]any{
		"sessionID": sessionID,
		"cwd":       workspace,
		"prompt":    "work",
		"goal":      "finish the task",
		"done":      "exit 0",
		"audit_cmd": "exit 1",
		"maxTurns":  1,
	})
	resp, err := postIdem(t, ts.URL+"/api/v1/prompt", string(body))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusUnprocessableEntity {
		data, _ := io.ReadAll(resp.Body)
		t.Fatalf("status = %d, body=%s", resp.StatusCode, data)
	}
	runs, err := s.ledger.ListRunsBySession(context.Background(), sessionID, 10)
	if err != nil || len(runs) != 1 {
		t.Fatalf("runs = %+v, err = %v", runs, err)
	}
	if runs[0].Status != run.StatusFailed {
		t.Fatalf("run = %+v, want failed", runs[0])
	}
	events, err := s.st.EventsSince(context.Background(), sessionID, 0, 100)
	if err != nil {
		t.Fatal(err)
	}
	got := findAuditEvent(t, events)
	if got.Passed || got.RunID != runs[0].ID || len(got.Checks) != 1 || got.Checks[0].Passed || got.Checks[0].Name != "audit-cmd-1" {
		t.Fatalf("audit event = %+v (run %q)", got, runs[0].ID)
	}
}

func TestServeGoalWithoutAuditWarns(t *testing.T) {
	workspace := t.TempDir()
	fp := startFakeProvider(t, func(int, provider.ChatRequest) provider.ChatResponse { return chatText("done") })
	t.Setenv("CREATECODE_BASE_URL", fp.baseURL)
	t.Setenv("CREATECODE_API_KEY", "local-test")
	t.Setenv("CREATECODE_MODEL", "local")
	s := newTestServer(t, 1, time.Second)
	sessionID, err := s.st.CreateSession(context.Background(), "no audit", workspace, "")
	if err != nil {
		t.Fatal(err)
	}
	plan := promptPlan{Goal: "finish", Done: "exit 0", MaxTurns: 1}
	ctx := withPromptPlan(context.Background(), plan)
	var runErr error
	stderr := captureRunStderr(t, func() {
		_, _, runErr = runPromptCore(ctx, s.st, s.live, s.agents, s.ledger, sessionID, workspace, "work", "plan")
	})
	if runErr != nil {
		t.Fatal(runErr)
	}
	if !strings.Contains(stderr, "audit undefined") {
		t.Fatalf("stderr = %q, want the audit-undefined warning", stderr)
	}
}
