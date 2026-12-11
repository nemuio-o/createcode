package tool

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/nemuio-o/createcode/internal/bgjob"
)

// TestBackgroundJobsHelperProcess is not a real test: background jobs launch the
// test binary itself with a mode after "--" so the test works on every OS.
func TestBackgroundJobsHelperProcess(t *testing.T) {
	mode := ""
	for i, arg := range os.Args {
		if arg == "--" && i+1 < len(os.Args) {
			mode = os.Args[i+1]
		}
	}
	switch mode {
	case "":
		return
	case "print":
		os.Stdout.WriteString("tool-out\n")
		os.Stderr.WriteString("tool-err\n")
		os.Exit(0)
	case "sleep":
		time.Sleep(2 * time.Minute)
		os.Exit(0)
	}
	os.Exit(2)
}

func helperJobArgs(mode string, timeoutSec int) map[string]any {
	body := map[string]any{
		"action":  "start",
		"command": os.Args[0],
		"args":    []string{"-test.run=TestBackgroundJobsHelperProcess", "--", mode},
	}
	if timeoutSec != 0 {
		body["timeout_sec"] = timeoutSec
	}
	return body
}

func runBackgroundTool(t *testing.T, tl BackgroundJobsTool, body map[string]any) ([]byte, error) {
	t.Helper()
	raw, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	res, err := tl.Run(context.Background(), raw)
	if err != nil {
		return nil, err
	}
	return []byte(res.Output), nil
}

func backgroundStart(t *testing.T, tl BackgroundJobsTool, body map[string]any) bgjob.Job {
	t.Helper()
	out, err := runBackgroundTool(t, tl, body)
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	var job bgjob.Job
	if err := json.Unmarshal(out, &job); err != nil {
		t.Fatalf("start output %q: %v", out, err)
	}
	if job.ID == "" {
		t.Fatalf("start returned no id: %q", out)
	}
	return job
}

type backgroundGetResult struct {
	bgjob.Job
	StdoutTail []string `json:"stdout_tail"`
	StderrTail []string `json:"stderr_tail"`
}

func backgroundWait(t *testing.T, tl BackgroundJobsTool, id, want string) backgroundGetResult {
	t.Helper()
	var out backgroundGetResult
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		data, err := runBackgroundTool(t, tl, map[string]any{"action": "get", "id": id})
		if err != nil {
			t.Fatalf("get: %v", err)
		}
		out = backgroundGetResult{}
		if err := json.Unmarshal(data, &out); err != nil {
			t.Fatalf("get output %q: %v", data, err)
		}
		if out.Status == bgjob.Status(want) {
			return out
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("job %s did not reach %s (last %s)", id, want, out.Status)
	return out
}

func newBackgroundTool(t *testing.T) (BackgroundJobsTool, string) {
	t.Helper()
	root := t.TempDir()
	ws, err := NewWorkspace(root)
	if err != nil {
		t.Fatal(err)
	}
	return BackgroundJobsTool{WS: ws, Manager: bgjob.NewWithLimit(t.TempDir(), 4)}, root
}

func TestBackgroundJobsLifecycle(t *testing.T) {
	tl, _ := newBackgroundTool(t)
	job := backgroundStart(t, tl, helperJobArgs("sleep", 0))
	t.Cleanup(func() {
		_, _ = runBackgroundTool(t, tl, map[string]any{"action": "stop", "id": job.ID})
	})

	running := backgroundWait(t, tl, job.ID, "running")
	if running.PID <= 0 {
		t.Fatalf("pid = %d", running.PID)
	}

	logs, err := runBackgroundTool(t, tl, map[string]any{"action": "logs", "id": job.ID, "tail_lines": 5})
	if err != nil {
		t.Fatalf("logs: %v", err)
	}
	var tail struct {
		Stdout []string `json:"stdout"`
		Stderr []string `json:"stderr"`
	}
	if err := json.Unmarshal(logs, &tail); err != nil {
		t.Fatalf("logs output %q: %v", logs, err)
	}

	out, err := runBackgroundTool(t, tl, map[string]any{"action": "stop", "id": job.ID})
	if err != nil {
		t.Fatalf("stop: %v", err)
	}
	var stopped bgjob.Job
	if err := json.Unmarshal(out, &stopped); err != nil {
		t.Fatal(err)
	}
	if stopped.Status != bgjob.StatusKilled {
		t.Fatalf("stopped status = %s", stopped.Status)
	}

	printJob := backgroundStart(t, tl, helperJobArgs("print", 0))
	done := backgroundWait(t, tl, printJob.ID, "exited")
	if done.ExitCode == nil || *done.ExitCode != 0 {
		t.Fatalf("exit_code = %v", done.ExitCode)
	}
	if !strings.Contains(strings.Join(done.StdoutTail, "\n"), "tool-out") {
		t.Fatalf("stdout tail = %v", done.StdoutTail)
	}
	if !strings.Contains(strings.Join(done.StderrTail, "\n"), "tool-err") {
		t.Fatalf("stderr tail = %v", done.StderrTail)
	}

	list, err := runBackgroundTool(t, tl, map[string]any{"action": "list"})
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	var listed struct {
		Jobs []bgjob.Job `json:"jobs"`
	}
	if err := json.Unmarshal(list, &listed); err != nil {
		t.Fatalf("list output %q: %v", list, err)
	}
	if len(listed.Jobs) != 2 {
		t.Fatalf("listed jobs = %d", len(listed.Jobs))
	}
}

func TestBackgroundJobsDenyCommand(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, ".createcode"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, ".createcode", "permissions"), []byte("deny_cmd=canary *\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	ws, err := NewWorkspace(root)
	if err != nil {
		t.Fatal(err)
	}
	tl := BackgroundJobsTool{WS: ws, Manager: bgjob.NewWithLimit(t.TempDir(), 4)}

	for _, body := range []map[string]any{
		{"action": "start", "command": "canary", "args": []string{"--run"}},
		{"action": "start", "command": "cmd", "args": []string{"/C", "canary", "--run"}},
		{"action": "start", "command": "sh", "args": []string{"-c", "canary --run"}},
		{"action": "start", "command": filepath.Join(root, "tools", "canary.exe"), "args": []string{"--run"}},
	} {
		if _, err := runBackgroundTool(t, tl, body); err == nil || !strings.Contains(err.Error(), "denied") {
			t.Fatalf("%v: error = %v, want denied", body, err)
		}
	}

	job := backgroundStart(t, tl, helperJobArgs("print", 0))
	backgroundWait(t, tl, job.ID, "exited")
}

func TestBackgroundJobsCwdConfined(t *testing.T) {
	tl, root := newBackgroundTool(t)
	outside := filepath.Join(filepath.Dir(root), "outside")
	body := helperJobArgs("print", 0)
	body["cwd"] = ".."
	if _, err := runBackgroundTool(t, tl, body); err == nil {
		t.Fatal("cwd escaping the workspace was accepted")
	}
	body["cwd"] = outside
	if _, err := runBackgroundTool(t, tl, body); err == nil {
		t.Fatal("absolute cwd outside the workspace was accepted")
	}
}

func TestBackgroundJobsLimit(t *testing.T) {
	root := t.TempDir()
	ws, err := NewWorkspace(root)
	if err != nil {
		t.Fatal(err)
	}
	tl := BackgroundJobsTool{WS: ws, Manager: bgjob.NewWithLimit(t.TempDir(), 1)}
	job := backgroundStart(t, tl, helperJobArgs("sleep", 0))
	t.Cleanup(func() {
		_, _ = runBackgroundTool(t, tl, map[string]any{"action": "stop", "id": job.ID})
	})
	if _, err := runBackgroundTool(t, tl, helperJobArgs("sleep", 0)); !errors.Is(err, bgjob.ErrLimit) {
		t.Fatalf("second start error = %v, want ErrLimit", err)
	}
}

func TestBackgroundJobsTimeout(t *testing.T) {
	tl, _ := newBackgroundTool(t)
	job := backgroundStart(t, tl, helperJobArgs("sleep", 1))
	done := backgroundWait(t, tl, job.ID, "timeout")
	if done.ExitCode != nil {
		t.Fatalf("exit_code = %v, want nil", *done.ExitCode)
	}
}

func TestBackgroundJobsUnknownID(t *testing.T) {
	tl, _ := newBackgroundTool(t)
	for _, action := range []string{"get", "logs", "stop"} {
		if _, err := runBackgroundTool(t, tl, map[string]any{"action": action, "id": "deadbeefdeadbeef"}); !errors.Is(err, bgjob.ErrNotFound) {
			t.Fatalf("%s error = %v, want ErrNotFound", action, err)
		}
	}
	if _, err := runBackgroundTool(t, tl, map[string]any{"action": "bogus"}); err == nil {
		t.Fatal("unknown action was accepted")
	}
}

func TestBackgroundJobsRegistered(t *testing.T) {
	ws, err := NewWorkspace(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := DefaultRegistry(ws).Get("background_jobs"); !ok {
		t.Fatal("background_jobs missing from the default registry")
	}
	if _, ok := ReadOnlyRegistry(ws).Get("background_jobs"); ok {
		t.Fatal("background_jobs must not be registered in the read-only registry")
	}
}
