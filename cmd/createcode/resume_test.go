package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nemuio-o/createcode/internal/agent"
	"github.com/nemuio-o/createcode/internal/provider"
	"github.com/nemuio-o/createcode/internal/run"
	"github.com/nemuio-o/createcode/internal/session"
)

func writeResponse(id, path, content string) provider.ChatResponse {
	return provider.ChatResponse{Choices: []provider.Choice{{Message: provider.Message{
		Role: provider.RoleAssistant,
		ToolCalls: []provider.ToolCall{{ID: id, Type: "function", Function: provider.FunctionCall{
			Name: "write", Arguments: `{"path":"` + path + `","content":"` + content + `"}`,
		}}},
	}}}}
}

func TestRunResumeContinuesAfterTurnLimit(t *testing.T) {
	dir := t.TempDir()
	fp := startFakeProvider(t, func(n int, _ provider.ChatRequest) provider.ChatResponse {
		switch n {
		case 0:
			return writeResponse("first", "result.txt", "partial")
		case 1:
			return chatText("first attempt stopped")
		case 2:
			return writeResponse("second", "result.txt", "stable")
		default:
			return chatText("finished")
		}
	})
	db := setRunEnv(t, fp.baseURL, dir)
	done := fileContentCommand("result.txt", "stable")
	if err := runCmd([]string{"--cwd", dir, "--yes", "--mode", "build", "--goal", "make result stable", "--done", done, "--audit-cmd", "exit 0", "--max-turns", "1", "write result.txt"}); !errors.Is(err, agent.ErrGoalIncomplete) {
		t.Fatalf("first run err = %v, want ErrGoalIncomplete", err)
	}
	runs := runsFromDB(t, db)
	if len(runs) != 1 {
		t.Fatalf("run rows = %d, want 1", len(runs))
	}
	first := runs[0]
	if first.Status != run.StatusFailed || first.StopReason != stopMaxTurns || first.MaxTurns != 1 {
		t.Fatalf("first run = %+v", first)
	}

	if err := runCmd([]string{"--resume", first.ID, "--yes", "--audit-cmd", "exit 0"}); err != nil {
		t.Fatalf("resume: %v", err)
	}
	runs = runsFromDB(t, db)
	if len(runs) != 2 {
		t.Fatalf("run rows = %d, want 2", len(runs))
	}
	resumed := runs[0]
	if resumed.Status != run.StatusCompleted || resumed.StopReason != stopDone {
		t.Fatalf("resumed run = %+v", resumed)
	}
	if resumed.ParentRunID != first.ID {
		t.Fatalf("parent run = %q, want %q", resumed.ParentRunID, first.ID)
	}
	if resumed.SessionID != first.SessionID || resumed.Goal != first.Goal || resumed.DoneCmd != first.DoneCmd {
		t.Fatalf("resumed run did not reuse the recorded plan: %+v", resumed)
	}
	if resumed.Turns != 1 || resumed.MaxTurns != 1 {
		t.Fatalf("resumed turns = %d/%d, want 1/1", resumed.Turns, resumed.MaxTurns)
	}
	content, err := os.ReadFile(filepath.Join(dir, "result.txt"))
	if err != nil || strings.TrimSpace(string(content)) != "stable" {
		t.Fatalf("result.txt = %q, err=%v", content, err)
	}
	if fp.count() != 4 {
		t.Fatalf("provider calls = %d, want 4", fp.count())
	}
	found := false
	for _, m := range fp.last().Messages {
		if m.Role == provider.RoleUser && strings.Contains(m.Content, "turn limit") {
			found = true
		}
	}
	if !found {
		t.Fatalf("resume prompt missing the turn-limit note: %+v", fp.last().Messages)
	}
}

func TestRunResumeRejectsCompletedGoal(t *testing.T) {
	dir := t.TempDir()
	fp := startFakeProvider(t, func(int, provider.ChatRequest) provider.ChatResponse { return chatText("ok") })
	db := setRunEnv(t, fp.baseURL, dir)
	if err := runCmd([]string{"--cwd", dir, "--yes", "--goal", "already done", "--done", "exit 0", "--audit-cmd", "exit 0", "--max-turns", "2", "go"}); err != nil {
		t.Fatal(err)
	}
	runs := runsFromDB(t, db)
	if len(runs) != 1 || runs[0].Status != run.StatusCompleted {
		t.Fatalf("runs = %+v", runs)
	}
	err := runCmd([]string{"--resume", runs[0].ID, "--yes"})
	if err == nil || !strings.Contains(err.Error(), "already completed") {
		t.Fatalf("err = %v, want completed rejection", err)
	}
	if fp.count() != 1 {
		t.Fatalf("provider calls = %d, want 1", fp.count())
	}
	if got := len(runsFromDB(t, db)); got != 1 {
		t.Fatalf("run rows = %d, want 1", got)
	}
}

func TestRunResumeRejectsUnsafeRuns(t *testing.T) {
	dir := t.TempDir()
	fp := startFakeProvider(t, func(int, provider.ChatRequest) provider.ChatResponse { return chatText("unused") })
	db := setRunEnv(t, fp.baseURL, dir)
	st, err := session.Open(db)
	if err != nil {
		t.Fatal(err)
	}
	ledger, err := run.New(st.DB())
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	plan := func(runID, leaseID string) {
		t.Helper()
		if err := ledger.SetRunPlanOwned(ctx, runID, leaseID, "make result", "exit 0", 1); err != nil {
			t.Fatal(err)
		}
		if err := ledger.SetRunProgressOwned(ctx, runID, leaseID, 1, stopMaxTurns); err != nil {
			t.Fatal(err)
		}
	}

	unknownID, unknownLease, err := ledger.Begin(ctx, "ses_unknown")
	if err != nil {
		t.Fatal(err)
	}
	plan(unknownID, unknownLease)
	if err := ledger.FinishOwned(ctx, unknownID, unknownLease, run.StatusInterrupted); err != nil {
		t.Fatal(err)
	}

	pendingID, pendingLease, err := ledger.Begin(ctx, "ses_pending")
	if err != nil {
		t.Fatal(err)
	}
	plan(pendingID, pendingLease)
	if _, err := ledger.IntentOwned(ctx, pendingID, pendingLease, "ses_pending", "write"); err != nil {
		t.Fatal(err)
	}
	if err := ledger.FinishOwned(ctx, pendingID, pendingLease, run.StatusFailed); err != nil {
		t.Fatal(err)
	}
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}

	err = runCmd([]string{"--resume", unknownID, "--yes"})
	if err == nil || !strings.Contains(err.Error(), "unknown outcome") {
		t.Fatalf("interrupted err = %v, want unknown-outcome rejection", err)
	}
	err = runCmd([]string{"--resume", pendingID, "--yes"})
	if err == nil || !strings.Contains(err.Error(), "unfinished write intent") {
		t.Fatalf("pending intent err = %v, want unfinished-intent rejection", err)
	}
	if fp.count() != 0 {
		t.Fatalf("provider calls = %d, want 0", fp.count())
	}
	if got := len(runsFromDB(t, db)); got != 2 {
		t.Fatalf("run rows = %d, want 2 (no resumed rows)", got)
	}
}
