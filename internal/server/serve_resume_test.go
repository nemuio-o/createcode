package server

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/nemuio-o/createcode/internal/provider"
	"github.com/nemuio-o/createcode/internal/run"
)

func TestRunResumeEndpointContinuesRecordedGoalOnce(t *testing.T) {
	workspace := t.TempDir()
	doneCommand := fileExistsCommand("ready.txt")
	fp := startFakeProvider(t, func(int, provider.ChatRequest) provider.ChatResponse {
		if err := os.WriteFile(filepath.Join(workspace, "ready.txt"), []byte("ready"), 0o600); err != nil {
			t.Errorf("write synthetic completion marker: %v", err)
		}
		return chatText("continued from the recorded goal")
	})
	t.Setenv("CREATECODE_BASE_URL", fp.baseURL)
	t.Setenv("CREATECODE_API_KEY", "local-test")
	t.Setenv("CREATECODE_MODEL", "local")
	s := newTestServer(t, 1, time.Second)
	sessionID, err := s.st.CreateSession(context.Background(), "resume goal", workspace, "")
	if err != nil {
		t.Fatal(err)
	}
	sourceID, err := s.ledger.AdmitRunWithAgent(context.Background(), sessionID, "original prompt", "plan", workspace, "", "", "", "")
	if err != nil {
		t.Fatal(err)
	}
	leaseID, err := s.ledger.Adopt(context.Background(), sourceID)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.ledger.SetRunPlanOwned(context.Background(), sourceID, leaseID, "finish the goal", doneCommand, 1); err != nil {
		t.Fatal(err)
	}
	if err := s.ledger.SetRunProgressOwned(context.Background(), sourceID, leaseID, 1, stopMaxTurns); err != nil {
		t.Fatal(err)
	}
	if err := s.ledger.FinishOwned(context.Background(), sourceID, leaseID, run.StatusFailed); err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(s.handler())
	defer ts.Close()

	resp, err := postIdem(t, ts.URL+"/api/v1/runs/"+sourceID+"/resume", `{"maxTurns":1}`)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusAccepted {
		data, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		t.Fatalf("resume status = %d, body=%s", resp.StatusCode, data)
	}
	var accepted struct {
		RunID string `json:"runID"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&accepted); err != nil {
		resp.Body.Close()
		t.Fatal(err)
	}
	resp.Body.Close()
	if accepted.RunID == "" {
		t.Fatal("resume response omitted the child Run ID")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := s.waitAsyncRuns(ctx); err != nil {
		t.Fatal(err)
	}
	child, err := s.ledger.GetRun(context.Background(), accepted.RunID)
	if err != nil {
		t.Fatal(err)
	}
	if child == nil || child.Status != run.StatusCompleted || child.ParentRunID != sourceID || child.Goal != "finish the goal" || child.DoneCmd != doneCommand || child.MaxTurns != 1 {
		t.Fatalf("resumed child = %+v", child)
	}
	if fp.count() != 1 {
		t.Fatalf("provider requests = %d, want 1", fp.count())
	}

	duplicate, err := postIdem(t, ts.URL+"/api/v1/runs/"+sourceID+"/resume", `{"maxTurns":1}`)
	if err != nil {
		t.Fatal(err)
	}
	duplicate.Body.Close()
	if duplicate.StatusCode != http.StatusConflict {
		t.Fatalf("second resume status = %d, want 409", duplicate.StatusCode)
	}
	if fp.count() != 1 {
		t.Fatalf("provider requests after duplicate = %d, want 1", fp.count())
	}
}

func TestRunDetailReportsResumeEligibility(t *testing.T) {
	workspace := t.TempDir()
	doneCommand := fileExistsCommand("ready.txt")
	fp := startFakeProvider(t, func(int, provider.ChatRequest) provider.ChatResponse {
		if err := os.WriteFile(filepath.Join(workspace, "ready.txt"), []byte("ready"), 0o600); err != nil {
			t.Errorf("write synthetic completion marker: %v", err)
		}
		return chatText("continued from the recorded goal")
	})
	t.Setenv("CREATECODE_BASE_URL", fp.baseURL)
	t.Setenv("CREATECODE_API_KEY", "local-test")
	t.Setenv("CREATECODE_MODEL", "local")
	s := newTestServer(t, 1, time.Second)
	sessionID, err := s.st.CreateSession(context.Background(), "resume detail", workspace, "")
	if err != nil {
		t.Fatal(err)
	}
	sourceID, err := s.ledger.AdmitRunWithAgent(context.Background(), sessionID, "original prompt", "plan", workspace, "", "", "", "")
	if err != nil {
		t.Fatal(err)
	}
	leaseID, err := s.ledger.Adopt(context.Background(), sourceID)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.ledger.SetRunPlanOwned(context.Background(), sourceID, leaseID, "finish the goal", doneCommand, 1); err != nil {
		t.Fatal(err)
	}
	if err := s.ledger.SetRunProgressOwned(context.Background(), sourceID, leaseID, 1, stopMaxTurns); err != nil {
		t.Fatal(err)
	}
	if err := s.ledger.FinishOwned(context.Background(), sourceID, leaseID, run.StatusFailed); err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(s.handler())
	defer ts.Close()

	detail := getJSON(t, ts.URL+"/api/v1/runs/"+sourceID+"/detail")
	resume, ok := detail["resume"].(map[string]any)
	if !ok || resume["eligible"] != true {
		t.Fatalf("resume = %+v, want eligible", detail["resume"])
	}
	if _, present := resume["reason"]; present {
		t.Fatalf("eligible resume should omit reason: %+v", resume)
	}

	resp, err := postIdem(t, ts.URL+"/api/v1/runs/"+sourceID+"/resume", `{"maxTurns":1}`)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusAccepted {
		data, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		t.Fatalf("resume status = %d, body=%s", resp.StatusCode, data)
	}
	var accepted struct {
		RunID string `json:"runID"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&accepted); err != nil {
		resp.Body.Close()
		t.Fatal(err)
	}
	resp.Body.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := s.waitAsyncRuns(ctx); err != nil {
		t.Fatal(err)
	}

	detail = getJSON(t, ts.URL+"/api/v1/runs/"+sourceID+"/detail")
	resume, ok = detail["resume"].(map[string]any)
	if !ok || resume["eligible"] != false || resume["reason"] != "already_resumed" || resume["resumed_run_id"] != accepted.RunID {
		t.Fatalf("resume after POST = %+v, want already_resumed with child %s", detail["resume"], accepted.RunID)
	}
}

func TestRunResumeEndpointRejectsUnknownOutcome(t *testing.T) {
	workspace := t.TempDir()
	s := newTestServer(t, 1, time.Second)
	sessionID, err := s.st.CreateSession(context.Background(), "unsafe resume", workspace, "")
	if err != nil {
		t.Fatal(err)
	}
	sourceID, err := s.ledger.AdmitRun(context.Background(), sessionID, "prompt", "plan", workspace, "", "", "")
	if err != nil {
		t.Fatal(err)
	}
	leaseID, err := s.ledger.Adopt(context.Background(), sourceID)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.ledger.SetRunPlanOwned(context.Background(), sourceID, leaseID, "goal", "exit 0", 1); err != nil {
		t.Fatal(err)
	}
	if err := s.ledger.SetRunProgressOwned(context.Background(), sourceID, leaseID, 1, stopMaxTurns); err != nil {
		t.Fatal(err)
	}
	if err := s.ledger.FinishOwned(context.Background(), sourceID, leaseID, run.StatusInterrupted); err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(s.handler())
	defer ts.Close()
	resp, err := postIdem(t, ts.URL+"/api/v1/runs/"+sourceID+"/resume", `{}`)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusConflict {
		data, _ := io.ReadAll(resp.Body)
		t.Fatalf("unknown-outcome resume status = %d, body=%s", resp.StatusCode, data)
	}
	if _, err := os.Stat(filepath.Join(workspace, "ready.txt")); !os.IsNotExist(err) {
		t.Fatalf("resume touched the workspace before rejection: stat error=%v", err)
	}
}
