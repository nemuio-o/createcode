package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWorkflowCmdSaveListShowRm(t *testing.T) {
	dir := t.TempDir()
	out := captureStdout(t, func() {
		if err := workflowCmd([]string{"save", "w", "echo a", "echo b", "--cwd", dir}); err != nil {
			t.Errorf("save: %v", err)
		}
	})
	if !strings.Contains(out, "w.json") {
		t.Fatalf("save output = %q, want path containing w.json", out)
	}
	out = captureStdout(t, func() {
		if err := workflowCmd([]string{"list", "--cwd", dir}); err != nil {
			t.Errorf("list: %v", err)
		}
	})
	if !strings.Contains(out, "w") {
		t.Fatalf("list output = %q, want to contain w", out)
	}
	out = captureStdout(t, func() {
		if err := workflowCmd([]string{"show", "w", "--cwd", dir}); err != nil {
			t.Errorf("show: %v", err)
		}
	})
	if !strings.Contains(out, "1. echo a") || !strings.Contains(out, "2. echo b") {
		t.Fatalf("show output = %q, want numbered steps", out)
	}
	if err := workflowCmd([]string{"rm", "w", "--cwd", dir}); err != nil {
		t.Fatalf("rm: %v", err)
	}
	out = captureStdout(t, func() {
		if err := workflowCmd([]string{"list", "--cwd", dir}); err != nil {
			t.Errorf("list after rm: %v", err)
		}
	})
	if out != "" {
		t.Fatalf("list after rm = %q, want empty", out)
	}
}

func TestWorkflowCmdRunDryRun(t *testing.T) {
	dir := t.TempDir()
	if err := workflowCmd([]string{"save", "w", "echo a", "echo b", "--cwd", dir}); err != nil {
		t.Fatalf("save: %v", err)
	}
	out := captureStdout(t, func() {
		if err := workflowCmd([]string{"run", "w", "--dry-run", "--cwd", dir}); err != nil {
			t.Errorf("run --dry-run: %v", err)
		}
	})
	if !strings.Contains(out, "echo a") || !strings.Contains(out, "echo b") {
		t.Fatalf("dry-run output = %q, want both steps", out)
	}
}

func TestWorkflowCmdRunRequiresYes(t *testing.T) {
	dir := t.TempDir()
	if err := workflowCmd([]string{"save", "w", "echo a", "--cwd", dir}); err != nil {
		t.Fatalf("save: %v", err)
	}
	err := workflowCmd([]string{"run", "w", "--cwd", dir})
	if err == nil || !strings.Contains(err.Error(), "--yes") {
		t.Fatalf("run error = %v, want mention of --yes", err)
	}
}

func TestWorkflowCmdRunExecutes(t *testing.T) {
	dir := t.TempDir()
	if err := workflowCmd([]string{"save", "w", "echo hello_wf", "--cwd", dir}); err != nil {
		t.Fatalf("save: %v", err)
	}
	var runErr error
	out := captureStdout(t, func() {
		runErr = workflowCmd([]string{"run", "w", "--yes", "--cwd", dir})
	})
	if runErr != nil {
		t.Fatalf("run --yes: %v", runErr)
	}
	if !strings.Contains(out, "hello_wf") {
		t.Fatalf("run output = %q, want hello_wf", out)
	}
}

func TestWorkflowCmdRunStopsOnFailure(t *testing.T) {
	dir := t.TempDir()
	captureStdout(t, func() {
		if err := workflowCmd([]string{"save", "w", "definitely-not-a-real-command-xyz123", "echo after", "--cwd", dir}); err != nil {
			t.Fatalf("save: %v", err)
		}
	})
	var runErr error
	out := captureStdout(t, func() {
		runErr = workflowCmd([]string{"run", "w", "--yes", "--cwd", dir})
	})
	if runErr == nil || !strings.Contains(runErr.Error(), "step 1") {
		t.Fatalf("run error = %v, want mention of step 1", runErr)
	}
	if strings.Contains(out, "after") {
		t.Fatalf("output = %q, step 2 must not run after step 1 fails", out)
	}
}

// "--" lets steps that look like flags through.
func TestWorkflowCmdSaveDashSeparator(t *testing.T) {
	dir := t.TempDir()
	if err := workflowCmd([]string{"save", "w", "--cwd", dir, "--", "-y", "echo b"}); err != nil {
		t.Fatalf("save: %v", err)
	}
	out := captureStdout(t, func() {
		if err := workflowCmd([]string{"show", "w", "--cwd", dir}); err != nil {
			t.Fatalf("show: %v", err)
		}
	})
	if !strings.Contains(out, "1. -y") || !strings.Contains(out, "2. echo b") {
		t.Fatalf("show output = %q, want steps [-y, echo b]", out)
	}
}

// A hand-edited empty workflow must not silently succeed.
func TestWorkflowCmdRunEmptySteps(t *testing.T) {
	dir := t.TempDir()
	wdir := filepath.Join(dir, ".createcode", "workflows")
	if err := os.MkdirAll(wdir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(wdir, "empty.json"), []byte(`{"name":"empty","steps":[]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := workflowCmd([]string{"run", "empty", "--yes", "--cwd", dir}); err == nil {
		t.Fatal("run empty workflow = nil error, want error")
	}
}

func TestWorkflowCmdErrors(t *testing.T) {
	dir := t.TempDir()
	if err := workflowCmd([]string{"bogus", "--cwd", dir}); err == nil {
		t.Fatal("unknown subcommand = nil error, want error")
	}
	if err := workflowCmd([]string{"show", "--cwd", dir}); err == nil {
		t.Fatal("show without name = nil error, want error")
	}
	if err := workflowCmd([]string{"save", "w", "--cwd", dir}); err == nil {
		t.Fatal("save without steps = nil error, want error")
	}
	if err := workflowCmd([]string{"list", "--nope", "--cwd", dir}); err == nil {
		t.Fatal("unknown flag = nil error, want error")
	}
}
