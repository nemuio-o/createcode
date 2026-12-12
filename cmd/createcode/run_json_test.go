package main

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/nemuio-o/createcode/internal/provider"
	"github.com/nemuio-o/createcode/internal/run"
)

func TestRunJSON(t *testing.T) {
	dir := t.TempDir()
	fp := startFakeProvider(t, func(int, provider.ChatRequest) provider.ChatResponse { return chatText("json ok") })
	db := setRunEnv(t, fp.baseURL, dir)
	t.Setenv("CREATECODE_MODEL", "test-model")
	t.Setenv("CREATECODE_PROFILE", "")
	t.Setenv("CREATECODE_USER_CONFIG", filepath.Join(dir, "missing-config"))
	t.Setenv("CREATECODE_RETRIES", "0")
	t.Setenv("CREATECODE_COMPACT", "0")

	_, sourceFile, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller failed")
	}
	repoRoot := filepath.Clean(filepath.Join(filepath.Dir(sourceFile), "..", ".."))
	binaryPath := filepath.Join(t.TempDir(), "createcode")
	if runtime.GOOS == "windows" {
		binaryPath += ".exe"
	}
	build := exec.Command("go", "build", "-o", binaryPath, "./cmd/createcode")
	build.Dir = repoRoot
	if output, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build CLI: %v: %s", err, output)
	}

	cmd := exec.Command(binaryPath, "run", "--cwd", dir, "--yes", "--json", "--goal", "answer", "--done", "exit 0", "--audit-cmd", "exit 0", "--max-turns", "2", "say ok")
	cmd.Dir = repoRoot
	cmd.Env = os.Environ()
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		t.Fatalf("run --json exited non-zero: %v (stderr %s)", err, stderr.String())
	}

	out := strings.TrimSpace(stdout.String())
	if !strings.HasPrefix(out, "{") {
		t.Fatalf("stdout does not start with a JSON object: %q", stdout.String())
	}
	type auditCheck struct {
		Name   string `json:"name"`
		Passed bool   `json:"passed"`
	}
	type auditResult struct {
		Passed bool         `json:"passed"`
		Checks []auditCheck `json:"checks"`
	}
	var got struct {
		SessionID  string       `json:"session_id"`
		RunID      string       `json:"run_id"`
		Status     string       `json:"status"`
		StopReason string       `json:"stop_reason"`
		Turns      int          `json:"turns"`
		Output     string       `json:"output"`
		Audit      *auditResult `json:"audit"`
	}
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("stdout is not a single JSON object: %v (%q)", err, stdout.String())
	}
	if got.Audit == nil || !got.Audit.Passed || len(got.Audit.Checks) != 1 || !got.Audit.Checks[0].Passed {
		t.Fatalf("audit = %+v, want one passing check", got.Audit)
	}
	if !strings.Contains(got.Output, "json ok") {
		t.Fatalf("output = %q, want the fake response text", got.Output)
	}
	if got.Status != run.StatusCompleted {
		t.Fatalf("status = %q, want %q", got.Status, run.StatusCompleted)
	}
	if got.Turns < 1 {
		t.Fatalf("turns = %d, want >= 1", got.Turns)
	}
	if got.RunID == "" {
		t.Fatal("run_id is empty")
	}
	runs := runsFromDB(t, db)
	if len(runs) == 0 || runs[0].ID != got.RunID {
		t.Fatalf("run row mismatch: runs=%+v run_id=%q", runs, got.RunID)
	}
	if got.SessionID == "" || runs[0].SessionID != got.SessionID {
		t.Fatalf("session_id = %q, run row session = %q", got.SessionID, runs[0].SessionID)
	}

	var failOut, failErr bytes.Buffer
	failCmd := exec.Command(binaryPath, "run", "--cwd", dir, "--yes", "--json", "--goal", "answer", "--done", "exit 0", "--audit-cmd", "exit 1", "--max-turns", "1", "say ok")
	failCmd.Dir = repoRoot
	failCmd.Env = os.Environ()
	failCmd.Stdout = &failOut
	failCmd.Stderr = &failErr
	if err := failCmd.Run(); err == nil {
		t.Fatalf("failing audit exited zero: stdout %s", failOut.String())
	}
	var failed struct {
		Status string       `json:"status"`
		Error  string       `json:"error"`
		Audit  *auditResult `json:"audit"`
	}
	if err := json.Unmarshal([]byte(strings.TrimSpace(failOut.String())), &failed); err != nil {
		t.Fatalf("failure stdout is not JSON: %v (%q)", err, failOut.String())
	}
	if failed.Status != run.StatusFailed || failed.Error == "" || failed.Audit == nil || failed.Audit.Passed {
		t.Fatalf("failure JSON = %+v", failed)
	}
	if len(failed.Audit.Checks) != 1 || failed.Audit.Checks[0].Passed {
		t.Fatalf("failure audit checks = %+v", failed.Audit.Checks)
	}
}
