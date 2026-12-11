package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/nemuio-o/createcode/internal/provider"
	"github.com/nemuio-o/createcode/internal/session"
)

// TestRunJSONAutoContinueEvents proves that --auto-continue performs one idle
// nudge and reports it as a JSON event (and persists it in the session log).
func TestRunJSONAutoContinueEvents(t *testing.T) {
	dir := t.TempDir()
	fp := startFakeProvider(t, func(n int, _ provider.ChatRequest) provider.ChatResponse {
		if n == 0 {
			return chatText("working on it")
		}
		return chatText("DONE")
	})
	db := setRunEnv(t, fp.baseURL, dir)
	t.Setenv("CREATECODE_MODEL", "test-model")
	t.Setenv("CREATECODE_PROFILE", "")
	t.Setenv("CREATECODE_USER_CONFIG", filepath.Join(dir, "missing-config"))
	t.Setenv("CREATECODE_RETRIES", "0")
	t.Setenv("CREATECODE_COMPACT", "0")
	t.Setenv("CREATECODE_AUTO_CONTINUE", "0")
	t.Setenv("CREATECODE_AUTO_CONTINUE_MAX", "3")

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

	cmd := exec.Command(binaryPath, "run", "--cwd", dir, "--yes", "--json", "--auto-continue", "finish")
	cmd.Dir = repoRoot
	cmd.Env = os.Environ()
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		t.Fatalf("run exited non-zero: %v (stderr %s)", err, stderr.String())
	}

	var got struct {
		SessionID  string `json:"session_id"`
		StopReason string `json:"stop_reason"`
		Output     string `json:"output"`
		Events     []struct {
			Type   string `json:"type"`
			Action string `json:"action"`
			Count  int    `json:"count"`
			Max    int    `json:"max"`
		} `json:"events"`
	}
	if err := json.Unmarshal([]byte(strings.TrimSpace(stdout.String())), &got); err != nil {
		t.Fatalf("stdout is not a single JSON object: %v (%q)", err, stdout.String())
	}
	if got.Output != "DONE" {
		t.Fatalf("output = %q, want DONE", got.Output)
	}
	if len(got.Events) != 1 {
		t.Fatalf("events = %+v, want one nudge event", got.Events)
	}
	if e := got.Events[0]; e.Type != "nudge" || e.Action != "injected" || e.Count != 1 || e.Max != 3 {
		t.Fatalf("nudge event = %+v", e)
	}

	st, err := session.Open(db)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	rows, err := st.EventsSince(context.Background(), got.SessionID, 0, 100)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, row := range rows {
		if row.Type == "nudge" && strings.Contains(row.Payload, `"action":"injected"`) {
			found = true
		}
	}
	if !found {
		t.Fatalf("persisted nudge event missing: %+v", rows)
	}
}
