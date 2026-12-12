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

	"github.com/nemuio-o/createcode/internal/run"
)

func TestRunRetryRequiresIdempotencyKey(t *testing.T) {
	s := newTestServer(t, 1, time.Second)
	ts := httptest.NewServer(s.handler())
	defer ts.Close()
	req, err := http.NewRequest(http.MethodPost, ts.URL+"/api/v1/runs/run_missing/retry", strings.NewReader(`{}`))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", resp.StatusCode)
	}
}

func TestRunRetryUnknownRun(t *testing.T) {
	s := newTestServer(t, 1, time.Second)
	ts := httptest.NewServer(s.handler())
	defer ts.Close()
	resp, err := postIdem(t, ts.URL+"/api/v1/runs/run_missing/retry", `{}`)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", resp.StatusCode)
	}
}

func TestRunRetryRejectsIneligibleRun(t *testing.T) {
	s := newTestServer(t, 1, time.Second)
	ctx := context.Background()
	runID, err := s.ledger.AdmitRun(ctx, "ses_completed", "p", "plan", t.TempDir(), "", "", "")
	if err != nil {
		t.Fatal(err)
	}
	leaseID, err := s.ledger.Adopt(ctx, runID)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.ledger.FinishOwned(ctx, runID, leaseID, run.StatusCompleted); err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(s.handler())
	defer ts.Close()
	resp, err := postIdem(t, ts.URL+"/api/v1/runs/"+runID+"/retry", `{}`)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusConflict {
		data, _ := io.ReadAll(resp.Body)
		t.Fatalf("status = %d, body = %s, want 409", resp.StatusCode, data)
	}
	var problem struct {
		Detail string `json:"detail"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&problem); err != nil {
		t.Fatal(err)
	}
	if problem.Detail != "completed" {
		t.Fatalf("detail = %q, want reason code completed", problem.Detail)
	}
}

func TestRunRetryAdmitsOnceFromFailedStep(t *testing.T) {
	s := newTestServer(t, 1, time.Second)
	ctx := context.Background()
	workspace := t.TempDir()
	sessionID, err := s.st.CreateSession(ctx, "retry", workspace, "")
	if err != nil {
		t.Fatal(err)
	}
	sourceID, err := s.ledger.AdmitRun(ctx, sessionID, "original prompt", "plan", workspace, "", "", "")
	if err != nil {
		t.Fatal(err)
	}
	leaseID, err := s.ledger.Adopt(ctx, sourceID)
	if err != nil {
		t.Fatal(err)
	}
	intent, err := s.ledger.Intent(ctx, sourceID, sessionID, "bash")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.ledger.Outcome(ctx, intent, "error"); err != nil {
		t.Fatal(err)
	}
	if err := s.ledger.SetRunErrorOwned(ctx, sourceID, leaseID, "synthetic failure"); err != nil {
		t.Fatal(err)
	}
	if err := s.ledger.SetRunTimeout(ctx, sourceID, 2000); err != nil {
		t.Fatal(err)
	}
	if err := s.ledger.FinishOwned(ctx, sourceID, leaseID, run.StatusFailed); err != nil {
		t.Fatal(err)
	}
	s.runFn = func(context.Context, *run.LiveRegistry, *agentRegistry, string, string, string, string) (string, string, error) {
		return sessionID, "ok", nil
	}
	ts := httptest.NewServer(s.handler())
	defer ts.Close()

	resp, err := postIdem(t, ts.URL+"/api/v1/runs/"+sourceID+"/retry", `{}`)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusAccepted {
		data, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		t.Fatalf("status = %d, body = %s, want 202", resp.StatusCode, data)
	}
	if !strings.HasPrefix(resp.Header.Get("Location"), "/api/v1/runs/") {
		t.Fatalf("Location = %q", resp.Header.Get("Location"))
	}
	var accepted struct {
		RunID       string `json:"runID"`
		RetriedFrom string `json:"retriedFrom"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&accepted); err != nil {
		resp.Body.Close()
		t.Fatal(err)
	}
	resp.Body.Close()
	if accepted.RunID == "" || accepted.RetriedFrom != sourceID {
		t.Fatalf("accepted = %+v", accepted)
	}

	waitCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := s.waitAsyncRuns(waitCtx); err != nil {
		t.Fatal(err)
	}
	child, err := s.ledger.GetRun(ctx, accepted.RunID)
	if err != nil || child == nil {
		t.Fatalf("child = %+v, err = %v", child, err)
	}
	if child.ParentRunID != sourceID || child.TimeoutMS != 2000 || child.Status != run.StatusCompleted {
		t.Fatalf("child = %+v", child)
	}
	wantPrompt := `The previous run stopped with an error at the step "bash": synthetic failure. Continue the original task from that step. Do not redo steps that already succeeded; check the current files first.`
	if child.Prompt != wantPrompt {
		t.Fatalf("prompt = %q, want %q", child.Prompt, wantPrompt)
	}

	second, err := postIdem(t, ts.URL+"/api/v1/runs/"+sourceID+"/retry", `{}`)
	if err != nil {
		t.Fatal(err)
	}
	defer second.Body.Close()
	if second.StatusCode != http.StatusConflict {
		data, _ := io.ReadAll(second.Body)
		t.Fatalf("second retry status = %d, body = %s, want 409", second.StatusCode, data)
	}
}

func TestRunDetailIncludesRetryEligibility(t *testing.T) {
	s := newTestServer(t, 1, time.Second)
	ctx := context.Background()
	workspace := t.TempDir()
	sessionID, err := s.st.CreateSession(ctx, "retry detail", workspace, "")
	if err != nil {
		t.Fatal(err)
	}
	runID, err := s.ledger.AdmitRun(ctx, sessionID, "p", "plan", workspace, "", "", "")
	if err != nil {
		t.Fatal(err)
	}
	leaseID, err := s.ledger.Adopt(ctx, runID)
	if err != nil {
		t.Fatal(err)
	}
	intent, err := s.ledger.Intent(ctx, runID, sessionID, "edit")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.ledger.Outcome(ctx, intent, "error"); err != nil {
		t.Fatal(err)
	}
	if err := s.ledger.FinishOwned(ctx, runID, leaseID, run.StatusFailed); err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(s.handler())
	defer ts.Close()
	detail := getJSON(t, ts.URL+"/api/v1/runs/"+runID+"/detail")
	retry, ok := detail["retry"].(map[string]any)
	if !ok {
		t.Fatalf("retry = %+v, want an object", detail["retry"])
	}
	if retry["eligible"] != true || retry["failed_tool"] != "edit" {
		t.Fatalf("retry = %+v, want eligible with failed_tool edit", retry)
	}
	if _, present := retry["reason"]; present {
		t.Fatalf("eligible retry should omit reason: %+v", retry)
	}
}
