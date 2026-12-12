package main

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nemuio-o/createcode/internal/provider"
	"github.com/nemuio-o/createcode/internal/session"
)

func planTestSession(t *testing.T, db, dir string) (*session.Store, string) {
	t.Helper()
	st, err := session.Open(db)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	sessionID, err := st.CreateProjectSession(context.Background(), "plan", dir, "test-model")
	if err != nil {
		t.Fatal(err)
	}
	return st, sessionID
}

func submitCLIPlan(t *testing.T, st *session.Store, sessionID string) *session.Plan {
	t.Helper()
	p, err := st.SubmitPlan(context.Background(), sessionID, session.PlanInput{
		Summary:      "add the approval gate",
		Steps:        []string{"store the plan", "block build"},
		Files:        []string{"internal/session/plan.go"},
		Verification: []string{"go test ./..."},
	}, "agent")
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestRunBuildPlanApprovalGate(t *testing.T) {
	dir := t.TempDir()
	fp := startFakeProvider(t, func(int, provider.ChatRequest) provider.ChatResponse { return chatText("ok") })
	db := setRunEnv(t, fp.baseURL, dir)
	st, sessionID := planTestSession(t, db, dir)
	submitCLIPlan(t, st, sessionID)

	build := []string{"--cwd", dir, "--session", sessionID, "--mode", "build", "--yes", "implement it"}
	err := runCmd(build)
	if err == nil || !strings.Contains(err.Error(), "承認してください") {
		t.Fatalf("awaiting plan build err = %v", err)
	}
	if fp.count() != 0 {
		t.Fatalf("provider ran before approval: %d", fp.count())
	}

	if _, err := st.DecidePlan(context.Background(), sessionID, session.PlanDecisionApprove, "ok", "reviewer"); err != nil {
		t.Fatal(err)
	}
	if err := runCmd(build); err != nil {
		t.Fatal(err)
	}
	sys := systemMessage(fp.last())
	for _, want := range []string{"Approved plan v1", "add the approval gate", "store the plan", "internal/session/plan.go"} {
		if !strings.Contains(sys, want) {
			t.Fatalf("system prompt missing %q: %s", want, sys)
		}
	}
	plan, err := st.GetPlan(context.Background(), sessionID)
	if err != nil {
		t.Fatal(err)
	}
	if plan.Status != session.PlanStatusSuperseded {
		t.Fatalf("plan after build message = %s, want superseded", plan.Status)
	}
	if err := runCmd(build); err == nil || !strings.Contains(err.Error(), "承認してください") {
		t.Fatalf("superseded plan build err = %v", err)
	}
	if fp.count() != 1 {
		t.Fatalf("provider ran with a superseded plan: %d", fp.count())
	}

	stderr := captureStderr(t, func() {
		if err := runCmd(append(build, "--force-plan")); err != nil {
			t.Fatalf("force-plan build: %v", err)
		}
	})
	if !strings.Contains(stderr, "--force-plan") {
		t.Fatalf("force-plan warning missing: %q", stderr)
	}
	if fp.count() != 2 {
		t.Fatalf("provider calls = %d, want 2", fp.count())
	}
}

func TestPlanCommandDecisionsAndJSON(t *testing.T) {
	dir := t.TempDir()
	db := filepath.Join(dir, "cc.db")
	t.Setenv("CREATECODE_DB", db)
	st, sessionID := planTestSession(t, db, dir)
	submitCLIPlan(t, st, sessionID)

	out := captureStdout(t, func() {
		if err := planCmd([]string{sessionID}); err != nil {
			t.Fatal(err)
		}
	})
	if !strings.Contains(out, "awaiting_approval") || !strings.Contains(out, "store the plan") {
		t.Fatalf("plan display = %q", out)
	}

	out = captureStdout(t, func() {
		if err := planCmd([]string{"approve", sessionID, "--comment", "ship it"}); err != nil {
			t.Fatal(err)
		}
	})
	if !strings.Contains(out, "approved") || !strings.Contains(out, "ship it") {
		t.Fatalf("approve display = %q", out)
	}

	out = captureStdout(t, func() {
		if err := planCmd([]string{sessionID, "--json"}); err != nil {
			t.Fatal(err)
		}
	})
	var plan session.Plan
	if err := json.Unmarshal([]byte(out), &plan); err != nil {
		t.Fatalf("plan JSON = %q: %v", out, err)
	}
	if plan.Version != 1 || plan.Status != session.PlanStatusApproved || len(plan.History) != 2 {
		t.Fatalf("plan JSON = %+v", plan)
	}

	out = captureStdout(t, func() {
		if err := planCmd([]string{"revise", sessionID, "--comment", "tighten step 2"}); err != nil {
			t.Fatal(err)
		}
	})
	if !strings.Contains(out, "v2") || !strings.Contains(out, "draft") {
		t.Fatalf("revise display = %q", out)
	}

	if err := planCmd([]string{"reject", sessionID}); err == nil {
		t.Fatal("rejecting a draft succeeded")
	}
}

func TestPlanCommandRejectsUnknownSession(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("CREATECODE_DB", filepath.Join(dir, "cc.db"))
	if err := planCmd([]string{"ses_missing"}); err == nil || !strings.Contains(err.Error(), "no such session") {
		t.Fatalf("missing session err = %v", err)
	}
	if err := planCmd(nil); err == nil {
		t.Fatal("empty plan command succeeded")
	}
}
