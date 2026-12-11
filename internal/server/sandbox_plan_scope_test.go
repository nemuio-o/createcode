package server

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/nemuio-o/createcode/internal/provider"
	"github.com/nemuio-o/createcode/internal/session"
)

// sandboxWriteProvider asks for one write to notes/x.txt, then answers text.
func sandboxWriteProvider(t *testing.T) {
	t.Helper()
	fp := startFakeProvider(t, func(_ int, request provider.ChatRequest) provider.ChatResponse {
		last := request.Messages[len(request.Messages)-1]
		if last.Role != provider.RoleUser {
			return chatText("done")
		}
		return provider.ChatResponse{Choices: []provider.Choice{{Message: provider.Message{
			Role: provider.RoleAssistant,
			ToolCalls: []provider.ToolCall{{ID: "w1", Type: "function", Function: provider.FunctionCall{
				Name: "write", Arguments: `{"path":"notes/x.txt","content":"x"}`,
			}}},
		}}}}
	})
	t.Setenv("CREATECODE_BASE_URL", fp.baseURL)
	t.Setenv("CREATECODE_API_KEY", "synthetic-key")
	t.Setenv("CREATECODE_API_KEYS", "")
	t.Setenv("CREATECODE_MODEL", "synthetic-model")
	t.Setenv("CREATECODE_RETRIES", "0")
	t.Setenv("CREATECODE_COMPACT", "0")
	t.Setenv("CREATECODE_APPROVAL_MODE", "")
	t.Setenv("CREATECODE_APPROVAL_TIMEOUT", "1s")
	t.Setenv("CREATECODE_SANDBOX_CONFIG", filepath.Join(t.TempDir(), "sandbox.json"))
	t.Setenv("CREATECODE_APPROVAL_LOG", filepath.Join(t.TempDir(), "approvals.log"))
}

// In sandbox mode a write inside the folder runs without a prompt.
func TestSandboxModeWritesInsideFolderWithoutPrompt(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	sandboxWriteProvider(t)
	dir := t.TempDir()
	t.Setenv("CREATECODE_USER_CONFIG", filepath.Join(dir, "missing-user-config"))
	id, err := s.st.CreateProjectSession(context.Background(), "sandbox", dir, "synthetic-model")
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := runPromptCore(context.Background(), s.st, nil, nil, nil, id, dir, "write it", "build"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "notes", "x.txt")); err != nil {
		t.Fatalf("boundary write did not run without a prompt: %v", err)
	}
}

// An approved contract plan limits writes to its files: an edit outside them
// stops at the gate (here it times out, so nothing is written).
func TestSandboxModeContractPlanStopsWritesOutsideScope(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	sandboxWriteProvider(t)
	dir := t.TempDir()
	t.Setenv("CREATECODE_USER_CONFIG", filepath.Join(dir, "missing-user-config"))
	id, err := s.st.CreateProjectSession(context.Background(), "sandbox", dir, "synthetic-model")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.st.SubmitPlan(context.Background(), id, session.PlanInput{
		Summary: "scope", Steps: []string{"edit a"}, Files: []string{"src/a.go"}, Verification: []string{"test"},
	}, "agent"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.st.DecidePlan(context.Background(), id, session.PlanDecisionApprove, "", "reviewer"); err != nil {
		t.Fatal(err)
	}
	// Nobody answers the approval, so the run waits at the gate until the
	// deadline; the write must not have happened by then.
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, _, _ = runPromptCore(ctx, s.st, nil, nil, nil, id, dir, "write it", "build")
	approvals, err := s.st.ListApprovals(context.Background(), "", 50)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, a := range approvals {
		if a.Session == id && a.Tool == "write" && a.ReasonCode == "risk_outside_plan" {
			found = true
		}
	}
	if !found {
		t.Fatalf("no write approval with reason risk_outside_plan: %+v", approvals)
	}
	if _, err := os.Stat(filepath.Join(dir, "notes", "x.txt")); !os.IsNotExist(err) {
		t.Fatalf("write outside the approved plan ran without approval: %v", err)
	}
}
