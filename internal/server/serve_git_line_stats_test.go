package server

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

func TestGitStatusLineStatsAreOptInAndWorkspaceScoped(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not found in PATH")
	}
	s := newTestServer(t, 2, time.Second)
	s.token = "disposable-admin"
	for _, subject := range []string{"owner", "other"} {
		if err := s.st.SeedAPIToken(t.Context(), subject, "read", hashToken(subject+"-token")); err != nil {
			t.Fatal(err)
		}
	}
	sess, err := s.st.CreateTemporarySession(t.Context(), "git-line-stats", "request", t.TempDir(), "test", "model", "owner")
	if err != nil {
		t.Fatal(err)
	}
	run := func(args ...string) {
		t.Helper()
		cmd := exec.CommandContext(t.Context(), "git", args...)
		cmd.Dir = sess.CWD
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v: %s", args, err, out)
		}
	}
	if err := os.MkdirAll(sess.CWD, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sess.CWD, "tracked.txt"), []byte("before\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	run("init")
	run("config", "user.email", "test@example.invalid")
	run("config", "user.name", "test")
	run("add", ".")
	run("commit", "-m", "base")
	if err := os.WriteFile(filepath.Join(sess.CWD, "tracked.txt"), []byte("before\nafter\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sess.CWD, "new.txt"), []byte("not counted\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	ts := httptest.NewServer(s.handler())
	defer ts.Close()
	path := "/api/v1/git/status?cwd=" + url.QueryEscape(sess.CWD) + "&sessionID=" + url.QueryEscape(sess.ID)
	request := func(query, token string) (*http.Response, error) {
		req, err := http.NewRequest(http.MethodGet, ts.URL+path+query, nil)
		if err != nil {
			return nil, err
		}
		req.Header.Set("Authorization", "Bearer "+token)
		return ts.Client().Do(req)
	}

	resp, err := request("", "owner-token")
	if err != nil {
		t.Fatal(err)
	}
	var regular map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&regular); err != nil {
		resp.Body.Close()
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("default status code=%d, want 200", resp.StatusCode)
	}
	if _, exists := regular["LineStatsAvailable"]; exists {
		t.Fatal("default status request unexpectedly computed line stats")
	}

	resp, err = request("&includeLineStats=true", "other-token")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("foreign subject status=%d, want 403", resp.StatusCode)
	}

	resp, err = request("&includeLineStats=not-a-bool", "owner-token")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("invalid includeLineStats status=%d, want 400", resp.StatusCode)
	}

	resp, err = request("&includeLineStats=1", "owner-token")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		t.Fatalf("line-stats status=%d, body=%s", resp.StatusCode, body)
	}
	var status struct {
		LineStatsAvailable bool `json:"LineStatsAvailable"`
		LineStats          []struct {
			Path    string `json:"Path"`
			Added   *int   `json:"Added"`
			Deleted *int   `json:"Deleted"`
			Kind    string `json:"Kind"`
		} `json:"LineStats"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&status); err != nil {
		t.Fatal(err)
	}
	if !status.LineStatsAvailable || len(status.LineStats) != 2 {
		t.Fatalf("line stats = %+v, want two changed paths and available", status)
	}
	rows := make(map[string]struct {
		Added   *int
		Deleted *int
		Kind    string
	}, len(status.LineStats))
	for _, row := range status.LineStats {
		rows[row.Path] = struct {
			Added   *int
			Deleted *int
			Kind    string
		}{row.Added, row.Deleted, row.Kind}
	}
	if row := rows["tracked.txt"]; row.Kind != "text" || row.Added == nil || *row.Added != 1 || row.Deleted == nil || *row.Deleted != 0 {
		t.Fatalf("tracked stats=%+v, want +1/-0 text", row)
	}
	if row := rows["new.txt"]; row.Kind != "untracked" || row.Added != nil || row.Deleted != nil {
		t.Fatalf("untracked stats=%+v, want N/A", row)
	}
}
