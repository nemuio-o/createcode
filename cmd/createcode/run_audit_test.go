package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nemuio-o/createcode/internal/agent"
	"github.com/nemuio-o/createcode/internal/provider"
	"github.com/nemuio-o/createcode/internal/run"
	"github.com/nemuio-o/createcode/internal/session"
)

func captureRunStderr(t *testing.T, fn func()) string {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	old := os.Stderr
	os.Stderr = w
	defer func() { os.Stderr = old }()
	fn()
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	data, err := io.ReadAll(r)
	if err != nil {
		t.Fatal(err)
	}
	_ = r.Close()
	return string(data)
}

func TestRunDoneWithoutAuditWarnsAndCompletes(t *testing.T) {
	dir := t.TempDir()
	fp := startFakeProvider(t, func(int, provider.ChatRequest) provider.ChatResponse { return chatText("done") })
	db := setRunEnv(t, fp.baseURL, dir)
	var err error
	stderr := captureRunStderr(t, func() {
		err = runCmd([]string{"--cwd", dir, "--yes", "--done", "exit 0", "--max-turns", "1", "go"})
	})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(stderr, "audit undefined") {
		t.Fatalf("stderr = %q, want the audit-undefined warning", stderr)
	}
	runs := runsFromDB(t, db)
	if len(runs) != 1 || runs[0].Status != run.StatusCompleted || runs[0].StopReason != stopDone {
		t.Fatalf("run = %+v", runs)
	}
}

func TestRunAuditMissingSpecFileFailsClosed(t *testing.T) {
	dir := t.TempDir()
	fp := startFakeProvider(t, func(int, provider.ChatRequest) provider.ChatResponse { return chatText("done") })
	setRunEnv(t, fp.baseURL, dir)
	err := runCmd([]string{"--cwd", dir, "--yes", "--audit", "missing-audit.json", "--done", "exit 0", "--max-turns", "2", "go"})
	if err == nil {
		t.Fatal("a missing audit spec was accepted")
	}
	if fp.count() != 0 {
		t.Fatalf("provider calls = %d, want 0 before the spec error", fp.count())
	}
}

func TestRunAuditCommandNotFoundFailsClosed(t *testing.T) {
	dir := t.TempDir()
	fp := startFakeProvider(t, func(int, provider.ChatRequest) provider.ChatResponse { return chatText("done") })
	db := setRunEnv(t, fp.baseURL, dir)
	err := runCmd([]string{"--cwd", dir, "--yes", "--done", "exit 0", "--audit-cmd", "createcode-audit-command-that-does-not-exist", "--max-turns", "1", "go"})
	if !errors.Is(err, agent.ErrGoalIncomplete) {
		t.Fatalf("err = %v, want ErrGoalIncomplete", err)
	}
	runs := runsFromDB(t, db)
	if len(runs) != 1 || runs[0].Status != run.StatusFailed {
		t.Fatalf("run = %+v", runs)
	}
	st, err := session.Open(db)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	events, err := st.EventsSince(context.Background(), runs[0].SessionID, 0, 100)
	if err != nil {
		t.Fatal(err)
	}
	got := findAuditEvent(t, events)
	if got.Passed || len(got.Checks) != 1 || got.Checks[0].Passed || got.Checks[0].Error == "" {
		t.Fatalf("audit event = %+v", got)
	}
}

func TestRunAuditYAMLFilePasses(t *testing.T) {
	dir := t.TempDir()
	fp := startFakeProvider(t, func(int, provider.ChatRequest) provider.ChatResponse { return chatText("done") })
	db := setRunEnv(t, fp.baseURL, dir)
	spec := "goal: answer\nchecks:\n  - name: yaml\n    command: [\"go\", \"version\"]\n"
	if err := os.WriteFile(filepath.Join(dir, "audit.yaml"), []byte(spec), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := runCmd([]string{"--cwd", dir, "--yes", "--audit", "audit.yaml", "--done", "exit 0", "--max-turns", "1", "go"}); err != nil {
		t.Fatal(err)
	}
	runs := runsFromDB(t, db)
	if len(runs) != 1 || runs[0].Status != run.StatusCompleted || runs[0].StopReason != stopDone {
		t.Fatalf("run = %+v", runs)
	}
	st, err := session.Open(db)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	events, err := st.EventsSince(context.Background(), runs[0].SessionID, 0, 100)
	if err != nil {
		t.Fatal(err)
	}
	got := findAuditEvent(t, events)
	if !got.Passed || len(got.Checks) != 1 || got.Checks[0].Name != "yaml" {
		t.Fatalf("audit event = %+v", got)
	}
}

func TestRunAuditCmdPassRecordsEvent(t *testing.T) {
	dir := t.TempDir()
	fp := startFakeProvider(t, func(int, provider.ChatRequest) provider.ChatResponse { return chatText("done") })
	db := setRunEnv(t, fp.baseURL, dir)
	if err := runCmd([]string{"--cwd", dir, "--yes", "--done", "exit 0", "--audit-cmd", "exit 0", "--max-turns", "1", "go"}); err != nil {
		t.Fatal(err)
	}
	runs := runsFromDB(t, db)
	if len(runs) != 1 || runs[0].Status != run.StatusCompleted || runs[0].StopReason != stopDone {
		t.Fatalf("run = %+v", runs)
	}
	st, err := session.Open(db)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	events, err := st.EventsSince(context.Background(), runs[0].SessionID, 0, 100)
	if err != nil {
		t.Fatal(err)
	}
	got := findAuditEvent(t, events)
	if !got.Passed || got.RunID != runs[0].ID || len(got.Checks) != 1 || got.Checks[0].Name != "audit-cmd-1" || !got.Checks[0].Passed {
		t.Fatalf("audit event = %+v", got)
	}
}

func TestRunAuditEventUsesTheRunThatWasAudited(t *testing.T) {
	dir := t.TempDir()
	marker := filepath.Join(dir, "ready.marker")
	if err := os.WriteFile(marker, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	fp := startFakeProvider(t, func(n int, _ provider.ChatRequest) provider.ChatResponse {
		if n == 1 {
			_ = os.Remove(marker)
		}
		return chatText("attempt")
	})
	db := setRunEnv(t, fp.baseURL, dir)
	err := runCmd([]string{"--cwd", dir, "--yes", "--done", fileExistsCommand("ready.marker"), "--audit-cmd", "exit 1", "--max-turns", "2", "go"})
	if !errors.Is(err, agent.ErrGoalIncomplete) {
		t.Fatalf("err = %v, want ErrGoalIncomplete", err)
	}
	runs := runsFromDB(t, db)
	if len(runs) != 2 {
		t.Fatalf("runs = %+v, want two turns", runs)
	}
	if runs[0].Status != run.StatusFailed || runs[0].StopReason != stopMaxTurns {
		t.Fatalf("final run = %+v", runs[0])
	}
	st, err := session.Open(db)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	events, err := st.EventsSince(context.Background(), runs[0].SessionID, 0, 100)
	if err != nil {
		t.Fatal(err)
	}
	got := findAuditEvent(t, events)
	if got.RunID != runs[1].ID {
		t.Fatalf("audit run_id = %q, want the first turn %q (final run %q)", got.RunID, runs[1].ID, runs[0].ID)
	}
	if got.Passed {
		t.Fatalf("audit event = %+v, want a failed audit", got)
	}
}

func TestRunAuditRequiresDone(t *testing.T) {
	dir := t.TempDir()
	fp := startFakeProvider(t, func(int, provider.ChatRequest) provider.ChatResponse { return chatText("done") })
	setRunEnv(t, fp.baseURL, dir)
	err := runCmd([]string{"--cwd", dir, "--yes", "--audit-cmd", "exit 0", "go"})
	if err == nil || !strings.Contains(err.Error(), "require --done") {
		t.Fatalf("err = %v, want an audit-without-done error", err)
	}
	if fp.count() != 0 {
		t.Fatalf("provider calls = %d, want 0", fp.count())
	}
}

func TestRunAuditInlineSpecPasses(t *testing.T) {
	dir := t.TempDir()
	fp := startFakeProvider(t, func(int, provider.ChatRequest) provider.ChatResponse { return chatText("done") })
	db := setRunEnv(t, fp.baseURL, dir)
	spec := `{"goal":"answer","checks":[{"name":"inline","command":["go","version"],"timeout_sec":30}]}`
	if err := runCmd([]string{"--cwd", dir, "--yes", "--audit", spec, "--done", "exit 0", "--max-turns", "1", "go"}); err != nil {
		t.Fatal(err)
	}
	runs := runsFromDB(t, db)
	if len(runs) != 1 || runs[0].Status != run.StatusCompleted || runs[0].StopReason != stopDone {
		t.Fatalf("run = %+v", runs)
	}
	st, err := session.Open(db)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	events, err := st.EventsSince(context.Background(), runs[0].SessionID, 0, 100)
	if err != nil {
		t.Fatal(err)
	}
	got := findAuditEvent(t, events)
	if !got.Passed || len(got.Checks) != 1 || got.Checks[0].Name != "inline" || !got.Checks[0].Passed {
		t.Fatalf("audit event = %+v", got)
	}
}

func TestRunAuditFileFailureFailsRunAndRecordsEvent(t *testing.T) {
	dir := t.TempDir()
	fp := startFakeProvider(t, func(int, provider.ChatRequest) provider.ChatResponse { return chatText("done") })
	db := setRunEnv(t, fp.baseURL, dir)
	spec := `{"goal":"answer","checks":[{"name":"bad-topic","command":["go","help","definitely-not-an-audit-topic"],"timeout_sec":30}]}`
	if err := os.WriteFile(filepath.Join(dir, "audit.json"), []byte(spec), 0o600); err != nil {
		t.Fatal(err)
	}
	err := runCmd([]string{"--cwd", dir, "--yes", "--audit", "audit.json", "--done", "exit 0", "--max-turns", "1", "go"})
	if !errors.Is(err, agent.ErrGoalIncomplete) {
		t.Fatalf("err = %v, want ErrGoalIncomplete", err)
	}
	runs := runsFromDB(t, db)
	if len(runs) != 1 || runs[0].Status != run.StatusFailed || runs[0].StopReason != stopMaxTurns {
		t.Fatalf("run = %+v", runs)
	}
	st, err := session.Open(db)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	events, err := st.EventsSince(context.Background(), runs[0].SessionID, 0, 100)
	if err != nil {
		t.Fatal(err)
	}
	got := findAuditEvent(t, events)
	if got.Passed || len(got.Checks) != 1 || got.Checks[0].Name != "bad-topic" || got.Checks[0].Passed {
		t.Fatalf("audit event = %+v", got)
	}
}

func findAuditEvent(t *testing.T, events []session.EventRow) auditEvent {
	t.Helper()
	for _, event := range events {
		if event.Type != "audit" {
			continue
		}
		var got auditEvent
		if err := json.Unmarshal([]byte(event.Payload), &got); err != nil {
			t.Fatalf("audit event payload = %q: %v", event.Payload, err)
		}
		return got
	}
	t.Fatalf("no audit event in %+v", events)
	return auditEvent{}
}
