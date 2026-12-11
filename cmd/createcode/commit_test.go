package main

import (
	"os"
	"os/exec"
	"strings"
	"testing"
)

func initCommitRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	run := func(args ...string) {
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v: %s", args, err, out)
		}
	}
	run("init", "-q")
	run("config", "user.email", "t@e")
	run("config", "user.name", "t")
	return dir
}

func TestCommitMessage(t *testing.T) {
	cases := []struct {
		goal, prompt, want string
	}{
		{"do X\nmore", "", "createcode: do X"},
		{"", "fallback\nx", "createcode: fallback"},
		{"", "", "createcode: automated changes"},
	}
	for _, c := range cases {
		if got := commitMessage(c.goal, c.prompt); got != c.want {
			t.Fatalf("commitMessage(%q, %q) = %q, want %q", c.goal, c.prompt, got, c.want)
		}
	}
	long := strings.Repeat("a", 100)
	got := commitMessage(long, "")
	if want := "createcode: " + strings.Repeat("a", 72); got != want {
		t.Fatalf("long goal not truncated to 72 runes: len=%d", len([]rune(got)))
	}
}

func TestCommitCmd(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not found in PATH")
	}
	dir := initCommitRepo(t)
	if err := os.WriteFile(dir+"/a.txt", []byte("hello\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	out := captureStdout(t, func() {
		if err := commitCmd([]string{"-m", "hello", "--cwd", dir}); err != nil {
			t.Fatalf("commitCmd: %v", err)
		}
	})
	if !strings.Contains(out, "committed") {
		t.Fatalf("output = %q, want substring %q", out, "committed")
	}
	logOut, err := exec.Command("git", "-C", dir, "log", "--oneline").CombinedOutput()
	if err != nil {
		t.Fatalf("git log: %v: %s", err, logOut)
	}
	if !strings.Contains(string(logOut), "hello") {
		t.Fatalf("git log = %q, want substring %q", logOut, "hello")
	}
	again := captureStdout(t, func() {
		if err := commitCmd([]string{"-m", "hello", "--cwd", dir}); err != nil {
			t.Fatalf("commitCmd (clean): %v", err)
		}
	})
	if !strings.Contains(again, "nothing to commit") {
		t.Fatalf("output = %q, want substring %q", again, "nothing to commit")
	}
	js := captureStdout(t, func() {
		if err := commitCmd([]string{"-m", "hello", "--cwd", dir, "--json"}); err != nil {
			t.Fatalf("commitCmd (--json): %v", err)
		}
	})
	if !strings.Contains(js, `"committed"`) {
		t.Fatalf("json output = %q, want substring %q", js, `"committed"`)
	}
}

func TestCommitCmdErrors(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not found in PATH")
	}
	if err := commitCmd([]string{"-m"}); err == nil {
		t.Fatalf("-m without value: err = nil, want error")
	}
	if err := commitCmd([]string{"--bogus"}); err == nil {
		t.Fatalf("unknown flag: err = nil, want error")
	}
	if err := commitCmd([]string{"-m", "   "}); err == nil {
		t.Fatalf("whitespace message: err = nil, want error")
	}
	if err := commitCmd([]string{"-m", "x", "--cwd", t.TempDir()}); err == nil {
		t.Fatalf("non-repo cwd: err = nil, want error")
	}
}

// --message= / --cwd= forms are equivalent to the spaced forms.
func TestCommitCmdEqualsForms(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not found in PATH")
	}
	dir := initCommitRepo(t)
	if err := os.WriteFile(dir+"/b.txt", []byte("hi\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	out := captureStdout(t, func() {
		if err := commitCmd([]string{"--message=eq", "--cwd=" + dir}); err != nil {
			t.Fatalf("commitCmd: %v", err)
		}
	})
	if !strings.Contains(out, "committed") {
		t.Fatalf("output = %q, want substring committed", out)
	}
	logOut, err := exec.Command("git", "-C", dir, "log", "--oneline").CombinedOutput()
	if err != nil {
		t.Fatalf("git log: %v: %s", err, logOut)
	}
	if !strings.Contains(string(logOut), "eq") {
		t.Fatalf("git log = %q, want substring eq", logOut)
	}
}

func TestRunAutoCommitFlagRecognized(t *testing.T) {
	err := runCmd([]string{"--auto-commit"})
	if err == nil {
		t.Fatalf("runCmd(--auto-commit) with no prompt: err = nil, want usage error")
	}
	if !strings.Contains(err.Error(), "usage") {
		t.Fatalf("err = %q, want it to contain %q (flag should be recognized, not unknown)", err.Error(), "usage")
	}
}
