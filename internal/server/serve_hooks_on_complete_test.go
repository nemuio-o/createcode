package server

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/nemuio-o/createcode/internal/agent"
	"github.com/nemuio-o/createcode/internal/run"
	"github.com/nemuio-o/createcode/internal/workspacetrust"
)

func writeOnCompleteHook(t *testing.T, workspace, command string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(workspace, ".createcode"), 0o755); err != nil {
		t.Fatal(err)
	}
	payload, err := json.Marshal(map[string][]string{"on_complete": {command}})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(workspace, ".createcode", "hooks.json"), payload, 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestExecuteRunsOnCompleteHook(t *testing.T) {
	workspace := t.TempDir()
	workspacetrust.TrustForTest(t, workspace)
	command := `printf '%s' "$CREATECODE_RUN_STATUS" > on-complete.txt`
	if runtime.GOOS == "windows" {
		command = `echo %CREATECODE_RUN_STATUS% > on-complete.txt`
	}
	writeOnCompleteHook(t, workspace, command)

	s := newTestServer(t, 2, time.Second)
	sessionID, err := s.st.CreateSession(context.Background(), "hook", workspace, "model")
	if err != nil {
		t.Fatal(err)
	}
	s.runFn = func(_ context.Context, _ *run.LiveRegistry, _ *agentRegistry, sessionID, _, _, _ string) (string, string, error) {
		return sessionID, "reply", nil
	}
	if _, _, err := s.execute(context.Background(), sessionID, workspace, "hello", agent.ModePlan); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(workspace, "on-complete.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "completed") {
		t.Fatalf("on_complete status = %q, want completed", data)
	}
}

func TestFailingOnCompleteHookDoesNotChangeRunResult(t *testing.T) {
	workspace := t.TempDir()
	writeOnCompleteHook(t, workspace, "exit 1")

	s := newTestServer(t, 2, time.Second)
	sessionID, err := s.st.CreateSession(context.Background(), "hook", workspace, "model")
	if err != nil {
		t.Fatal(err)
	}
	sentinel := errors.New("run failed")
	s.runFn = func(_ context.Context, _ *run.LiveRegistry, _ *agentRegistry, sessionID, _, _, _ string) (string, string, error) {
		return sessionID, "", sentinel
	}
	if _, _, err := s.execute(context.Background(), sessionID, workspace, "hello", agent.ModePlan); !errors.Is(err, sentinel) {
		t.Fatalf("execute error = %v, want the original run error", err)
	}
}
