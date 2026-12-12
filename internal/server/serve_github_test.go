package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"testing"
	"time"
)

func TestParseRepo(t *testing.T) {
	cases := map[string]string{
		"https://github.com/owner/repo.git": "owner/repo",
		"https://github.com/owner/repo":     "owner/repo",
		"git@github.com:owner/repo.git":     "owner/repo",
	}
	for in, want := range cases {
		if got := parseRepo(in); got != want {
			t.Fatalf("parseRepo(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestGitHubEndpoint(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not available")
	}
	dir := t.TempDir()
	run := func(args ...string) {
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v: %s", args, err, out)
		}
	}
	run("init")
	run("config", "user.email", "t@t")
	run("config", "user.name", "t")
	run("remote", "add", "origin", "https://github.com/owner/repo.git")

	s := newTestServer(t, 2, time.Second)
	ts := httptest.NewServer(s.handler())
	defer ts.Close()
	resp, err := http.Get(ts.URL + "/api/v1/github?cwd=" + dir)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var out map[string]string
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil || out["repo"] != "owner/repo" || out["branch"] == "" {
		t.Fatalf("github = %+v, err = %v", out, err)
	}
}
