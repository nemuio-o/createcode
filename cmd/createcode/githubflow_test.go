package main

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nemuio-o/createcode/internal/githubflow"
)

func TestGithubHandleUsageErrors(t *testing.T) {
	cases := []struct {
		name string
		args []string
		want string
	}{
		{name: "no args", args: nil, want: "usage: createcode github handle"},
		{name: "wrong subcommand", args: []string{"run"}, want: "usage: createcode github handle"},
		{name: "no event file", args: []string{"handle"}, want: "usage: createcode github handle"},
		{name: "unknown flag", args: []string{"handle", "e.json", "--nope"}, want: "unknown github flag"},
		{name: "missing repo-root value", args: []string{"handle", "e.json", "--repo-root"}, want: "--repo-root requires a value"},
		{name: "empty repo-root", args: []string{"handle", "e.json", "--repo-root="}, want: "--repo-root requires a value"},
		{name: "flag as repo-root", args: []string{"handle", "e.json", "--repo-root", "--yes"}, want: "--repo-root requires a value"},
		{name: "bad timeout", args: []string{"handle", "e.json", "--timeout=zero"}, want: "invalid --timeout"},
		{name: "extra argument", args: []string{"handle", "a.json", "b.json"}, want: "unexpected argument"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := githubCmd(tc.args)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v, want substring %q", err, tc.want)
			}
		})
	}
}

func TestGithubHandleReadsEventFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "event.json")
	if err := os.WriteFile(path, []byte("{"), 0o644); err != nil {
		t.Fatal(err)
	}
	err := githubCmd([]string{"handle", path})
	if err == nil || !strings.Contains(err.Error(), "parse event JSON") {
		t.Fatalf("err = %v", err)
	}
}

func TestGithubHandleMissingEventFile(t *testing.T) {
	err := githubCmd([]string{"handle", filepath.Join(t.TempDir(), "missing.json")})
	if err == nil {
		t.Fatal("expected an error for a missing event file")
	}
}

func TestGithubHandleRejectsIncompleteEventBeforeRunning(t *testing.T) {
	path := filepath.Join(t.TempDir(), "event.json")
	body := `{"action":"created","repository":{"full_name":"o/r"},"comment":{"id":1,"body":"@cc do it","author_association":"MEMBER"},"issue":{"number":1,"pull_request":{}}}`
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	err := githubCmd([]string{"handle", path, "--repo-root", t.TempDir()})
	if err == nil || !strings.Contains(err.Error(), "comment.user.login") {
		t.Fatalf("err = %v, want a missing-field error", err)
	}
}

func gitOut(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %s: %v: %s", strings.Join(args, " "), err, out)
	}
	return strings.TrimSpace(string(out))
}

func gitCommit(t *testing.T, dir, msg string) {
	t.Helper()
	gitOut(t, dir, "-c", "user.email=test@example.com", "-c", "user.name=test", "commit", "--allow-empty", "-m", msg)
}

func TestGithubWorktreeUsesLocalPullRef(t *testing.T) {
	repo := t.TempDir()
	gitOut(t, repo, "init")
	gitCommit(t, repo, "base")
	gitCommit(t, repo, "pr head")
	prHead := gitOut(t, repo, "rev-parse", "HEAD")
	gitOut(t, repo, "update-ref", "refs/pull/1/head", prHead)
	gitOut(t, repo, "reset", "--hard", "HEAD~1")

	wt, err := githubWorktree(context.Background(), repo, "gh-1-1", githubflow.Event{Number: 1})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		cmd := exec.Command("git", "-C", repo, "worktree", "remove", "--force", wt)
		_ = cmd.Run()
	})
	if got := gitOut(t, wt, "rev-parse", "HEAD"); got != prHead {
		t.Fatalf("worktree HEAD = %s, want pull ref %s", got, prHead)
	}
}

func TestGithubWorktreeFetchesPullRef(t *testing.T) {
	remote := filepath.Join(t.TempDir(), "remote.git")
	gitOut(t, filepath.Dir(remote), "init", "--bare", remote)
	seed := t.TempDir()
	gitOut(t, seed, "init")
	gitCommit(t, seed, "base")
	gitCommit(t, seed, "pr head")
	prHead := gitOut(t, seed, "rev-parse", "HEAD")
	gitOut(t, seed, "remote", "add", "origin", remote)
	gitOut(t, seed, "push", "origin", "HEAD:refs/heads/main")
	gitOut(t, seed, "push", "origin", "HEAD:refs/pull/2/head")

	clone := filepath.Join(t.TempDir(), "clone")
	gitOut(t, filepath.Dir(clone), "clone", remote, clone)
	wt, err := githubWorktree(context.Background(), clone, "gh-2-2", githubflow.Event{Number: 2})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		cmd := exec.Command("git", "-C", clone, "worktree", "remove", "--force", wt)
		_ = cmd.Run()
	})
	if got := gitOut(t, wt, "rev-parse", "HEAD"); got != prHead {
		t.Fatalf("worktree HEAD = %s, want fetched pull ref %s", got, prHead)
	}
}

func TestGithubWorktreeUnknownPullRef(t *testing.T) {
	remote := filepath.Join(t.TempDir(), "remote.git")
	gitOut(t, filepath.Dir(remote), "init", "--bare", remote)
	seed := t.TempDir()
	gitOut(t, seed, "init")
	gitCommit(t, seed, "base")
	gitOut(t, seed, "remote", "add", "origin", remote)
	gitOut(t, seed, "push", "origin", "HEAD:refs/heads/main")

	clone := filepath.Join(t.TempDir(), "clone")
	gitOut(t, filepath.Dir(clone), "clone", remote, clone)
	_, err := githubWorktree(context.Background(), clone, "gh-9-9", githubflow.Event{Number: 9})
	if err == nil || !strings.Contains(err.Error(), "refs/pull/9/head") {
		t.Fatalf("err = %v, want a pull-ref resolution error", err)
	}
}
