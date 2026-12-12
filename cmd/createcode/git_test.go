package main

import (
	"context"
	"os"
	"os/exec"
	"strings"
	"testing"

	"github.com/nemuio-o/createcode/internal/gitops"
)

func TestGitStatusCmd(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not found in PATH")
	}
	dir := initCommitRepo(t)
	if err := os.WriteFile(dir+"/a.txt", []byte("hello\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	out := captureStdout(t, func() {
		if err := gitCmd([]string{"status", "--cwd", dir}); err != nil {
			t.Fatalf("gitCmd status: %v", err)
		}
	})
	if !strings.Contains(out, "## ") || !strings.Contains(out, "?? a.txt") {
		t.Fatalf("output = %q, want branch header and untracked a.txt", out)
	}

	js := captureStdout(t, func() {
		if err := gitCmd([]string{"status", "--cwd", dir, "--json"}); err != nil {
			t.Fatalf("gitCmd status --json: %v", err)
		}
	})
	for _, want := range []string{`"Branch"`, `"Path": "a.txt"`, `"Worktree": 63`} {
		if !strings.Contains(js, want) {
			t.Fatalf("json = %q, want substring %q", js, want)
		}
	}
}

func TestGitBranchCmd(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not found in PATH")
	}
	dir := initCommitRepo(t)
	if err := os.WriteFile(dir+"/a.txt", []byte("a\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := gitops.Commit(context.Background(), dir, "init"); err != nil {
		t.Fatalf("Commit: %v", err)
	}
	out := captureStdout(t, func() {
		if err := gitCmd([]string{"branch", "--cwd=" + dir}); err != nil {
			t.Fatalf("gitCmd branch: %v", err)
		}
	})
	if !strings.HasPrefix(strings.TrimSpace(out), "* ") {
		t.Fatalf("branch list = %q, want the current branch marked with *", out)
	}

	created := captureStdout(t, func() {
		if err := gitCmd([]string{"branch", "feature", "--cwd", dir}); err != nil {
			t.Fatalf("gitCmd branch feature: %v", err)
		}
	})
	if !strings.Contains(created, "created branch feature") {
		t.Fatalf("create output = %q", created)
	}

	sw := captureStdout(t, func() {
		if err := gitCmd([]string{"switch", "feature", "--cwd", dir}); err != nil {
			t.Fatalf("gitCmd switch: %v", err)
		}
	})
	if !strings.Contains(sw, "switched to feature") {
		t.Fatalf("switch output = %q", sw)
	}
	if err := gitCmd([]string{"switch", "missing", "--cwd", dir}); err == nil {
		t.Fatalf("switch missing: err = nil, want error")
	}
	_ = captureStdout(t, func() {
		if err := gitCmd([]string{"branch", "bad name", "--cwd", dir}); err == nil {
			t.Fatalf("invalid branch name: err = nil, want error")
		}
	})
}

func TestGitDiffCmd(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not found in PATH")
	}
	dir := initCommitRepo(t)
	if err := os.WriteFile(dir+"/a.txt", []byte("old\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := gitops.Commit(context.Background(), dir, "add a"); err != nil {
		t.Fatalf("Commit: %v", err)
	}
	if err := os.WriteFile(dir+"/a.txt", []byte("new\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	out := captureStdout(t, func() {
		if err := gitCmd([]string{"diff", "--cwd", dir}); err != nil {
			t.Fatalf("gitCmd diff: %v", err)
		}
	})
	if !strings.Contains(out, "+new") {
		t.Fatalf("diff output = %q, want the unstaged change", out)
	}
}

func TestGitCmdErrors(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not found in PATH")
	}
	if err := gitCmd(nil); err == nil {
		t.Fatalf("gitCmd(nil): err = nil, want usage error")
	}
	if err := gitCmd([]string{"bogus"}); err == nil {
		t.Fatalf("gitCmd(bogus): err = nil, want usage error")
	}
	if err := gitCmd([]string{"status", "--bogus"}); err == nil {
		t.Fatalf("gitCmd bad flag: err = nil, want usage error")
	}
	if err := gitCmd([]string{"status", "extra"}); err == nil {
		t.Fatalf("gitCmd two positionals: err = nil, want usage error")
	}
	if err := gitCmd([]string{"status", "--cwd", t.TempDir()}); err == nil {
		t.Fatalf("gitCmd non-repo: err = nil, want error")
	}
}
