package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/nemuio-o/createcode/internal/worktree"
)

func TestTemporaryWorkspaceWorktreeDeletionRequiresOwner(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	s.token = "test-admin"
	for _, subject := range []string{"owner", "other"} {
		if err := s.st.SeedAPIToken(t.Context(), subject, "read write", hashToken(subject+"-token")); err != nil {
			t.Fatal(err)
		}
	}
	sess, err := s.st.CreateTemporarySession(t.Context(), "delete-worktree", "request", t.TempDir(), "test", "model", "owner")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(sess.CWD, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"init"}, {"-c", "user.name=test", "-c", "user.email=test@example.invalid", "commit", "--allow-empty", "-m", "fixture"}} {
		cmd := exec.CommandContext(t.Context(), "git", args...)
		cmd.Dir = sess.CWD
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v: %s", args, err, out)
		}
	}
	path, err := worktree.Create(t.Context(), sess.CWD, "protected")
	if err != nil {
		t.Fatal(err)
	}
	marker := filepath.Join(path, "unsaved.txt")
	if err := os.WriteFile(marker, []byte("preserve me"), 0o600); err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(s.handler())
	defer ts.Close()
	for _, tc := range []struct {
		subject, session string
		want             int
	}{
		{"other", sess.ID, http.StatusForbidden},
		{"owner", "", http.StatusConflict},
		{"owner", "wrong-session", http.StatusConflict},
		{"owner", sess.ID, http.StatusNoContent},
	} {
		req, err := http.NewRequest(http.MethodDelete, ts.URL+"/api/v1/worktrees/protected?force=1&cwd="+url.QueryEscape(sess.CWD)+"&sessionID="+url.QueryEscape(tc.session), nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer "+tc.subject+"-token")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != tc.want {
			t.Fatalf("subject=%s session=%q: status=%d, want %d", tc.subject, tc.session, resp.StatusCode, tc.want)
		}
		if tc.want != http.StatusNoContent {
			if data, err := os.ReadFile(marker); err != nil || string(data) != "preserve me" {
				t.Fatalf("denied deletion changed marker: %q, %v", data, err)
			}
		} else if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Fatalf("owner deletion left worktree: %v", err)
		}
	}
}

func TestWorktreeCreateRemoveEndpoints(t *testing.T) {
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
	if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte("x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	run("add", ".")
	run("commit", "-m", "init")

	s := newTestServer(t, 2, time.Second)
	ts := httptest.NewServer(s.handler())
	defer ts.Close()

	body, _ := json.Marshal(map[string]string{"cwd": dir, "name": "wt1"})
	resp, err := http.Post(ts.URL+"/api/v1/worktrees", "application/json", strings.NewReader(string(body)))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create = %d, want 201", resp.StatusCode)
	}

	req, _ := http.NewRequest(http.MethodDelete, ts.URL+"/api/v1/worktrees/wt1?cwd="+dir+"&force=1", nil)
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("remove = %d, want 204", resp.StatusCode)
	}
}
