//go:build linux

package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

// TestParallelSIGINTStopsSubprocess verifies, with a real OS interrupt, that a
// running `parallel` invocation is cancelled: the process exits promptly (well
// before the in-flight request would return) and does not exit 0. It uses a
// local fake OpenAI-compatible server, so it needs no API key or external calls,
// and touches only temp directories.
//
// This test needs to send SIGINT to a child process, which is not meaningful on
// Windows, so it is built and run on Linux only (where CI executes it).
func TestParallelSIGINTStopsSubprocess(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("SIGINT subprocess test runs on linux only")
	}

	// Fake OpenAI-compatible server: it signals when a chat request arrives and
	// otherwise blocks until the request is cancelled or the test releases it.
	requestStarted := make(chan struct{}, 1)
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/models" {
			_ = json.NewEncoder(w).Encode(map[string]any{"data": []map[string]string{}})
			return
		}
		select {
		case requestStarted <- struct{}{}:
		default:
		}
		select {
		case <-release:
		case <-r.Context().Done():
			return
		case <-time.After(30 * time.Second):
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"choices": []map[string]any{{"message": map[string]any{"role": "assistant", "content": "done"}}},
		})
	}))
	defer srv.Close()
	defer close(release)

	tmp := t.TempDir()

	// Build the CLI under test.
	bin := filepath.Join(tmp, "createcode")
	build := exec.Command("go", "build", "-o", bin, ".")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build failed: %v\n%s", err, out)
	}

	repo := filepath.Join(tmp, "repo")
	if err := os.MkdirAll(repo, 0o755); err != nil {
		t.Fatal(err)
	}
	tasks := filepath.Join(tmp, "tasks.json")
	if err := os.WriteFile(tasks, []byte(`[{"id":"t1","prompt":"hi"}]`), 0o644); err != nil {
		t.Fatal(err)
	}

	cmd := exec.Command(bin, "parallel", "--tasks", tasks, "--max", "1", "--cwd", repo)
	cmd.Env = append(os.Environ(),
		"CREATECODE_BASE_URL="+srv.URL,
		"CREATECODE_API_KEY=test-key",
		"CREATECODE_MODEL=test-model",
	)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}

	// Wait until the task is actually in flight, then interrupt it.
	select {
	case <-requestStarted:
	case <-time.After(20 * time.Second):
		_ = cmd.Process.Kill()
		t.Fatal("the CLI never issued a request to the fake server")
	}
	if err := cmd.Process.Signal(os.Interrupt); err != nil {
		_ = cmd.Process.Kill()
		t.Fatalf("failed to send SIGINT: %v", err)
	}

	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case <-done:
	case <-time.After(15 * time.Second):
		_ = cmd.Process.Kill()
		t.Fatal("the CLI did not exit after SIGINT (running task was not cancelled)")
	}
	if cmd.ProcessState.Success() {
		t.Fatal("a cancelled run must not exit 0")
	}
}
