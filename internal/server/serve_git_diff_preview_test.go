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
	"strings"
	"testing"
	"time"
)

func TestGitStatusDiffPreviewIsOptInBoundedAndWorkspaceScoped(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not found in PATH")
	}
	s := newTestServer(t, 2, time.Second)
	s.token = "synthetic-admin"
	for _, subject := range []string{"owner", "other"} {
		if err := s.st.SeedAPIToken(t.Context(), subject, "read", hashToken(subject+"-token")); err != nil {
			t.Fatal(err)
		}
	}
	sess, err := s.st.CreateTemporarySession(t.Context(), "git-diff-preview", "request", t.TempDir(), "test", "model", "owner")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(sess.CWD, 0o755); err != nil {
		t.Fatal(err)
	}
	run := func(args ...string) {
		t.Helper()
		cmd := exec.CommandContext(t.Context(), "git", args...)
		cmd.Dir = sess.CWD
		if output, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v: %s", args, err, output)
		}
	}
	run("init")
	run("config", "user.email", "test@example.invalid")
	run("config", "user.name", "test")
	filePath := filepath.Join(sess.CWD, "src", "sample file.ts")
	if err := os.MkdirAll(filepath.Dir(filePath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filePath, []byte("first\nold\nlast\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	run("add", "--", "src/sample file.ts")
	run("commit", "-m", "base")
	if err := os.WriteFile(filePath, []byte("first\nstaged change\nlast\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	run("add", "--", "src/sample file.ts")
	if err := os.WriteFile(filePath, []byte("first\nstaged change\nworktree change\nlast\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sess.CWD, "untracked.txt"), []byte("do not return untracked content"), 0o644); err != nil {
		t.Fatal(err)
	}

	ts := httptest.NewServer(s.handler())
	defer ts.Close()
	base := "/api/v1/git/status?cwd=" + url.QueryEscape(sess.CWD) + "&sessionID=" + url.QueryEscape(sess.ID)
	request := func(query, token string) *http.Response {
		t.Helper()
		req, err := http.NewRequest(http.MethodGet, ts.URL+base+query, nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer "+token)
		resp, err := ts.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		return resp
	}

	regular := request("", "owner-token")
	var regularBody map[string]any
	if err := json.NewDecoder(regular.Body).Decode(&regularBody); err != nil {
		regular.Body.Close()
		t.Fatal(err)
	}
	regular.Body.Close()
	if regular.StatusCode != http.StatusOK {
		t.Fatalf("default status=%d, want 200", regular.StatusCode)
	}
	if _, exists := regularBody["DiffPreview"]; exists {
		t.Fatal("default status unexpectedly returned diff contents")
	}

	foreign := request("&includeDiffPreview=1", "other-token")
	foreign.Body.Close()
	if foreign.StatusCode != http.StatusForbidden {
		t.Fatalf("foreign subject status=%d, want 403", foreign.StatusCode)
	}
	invalid := request("&includeDiffPreview=not-a-bool", "owner-token")
	invalid.Body.Close()
	if invalid.StatusCode != http.StatusBadRequest {
		t.Fatalf("invalid opt-in status=%d, want 400", invalid.StatusCode)
	}

	resp := request("&includeDiffPreview=1", "owner-token")
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		t.Fatalf("preview status=%d body=%s", resp.StatusCode, body)
	}
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(body), "staged change") || !strings.Contains(string(body), "worktree change") || !strings.Contains(string(body), "old") {
		t.Fatalf("preview missing actual staged/worktree hunk content: %s", body)
	}
	if strings.Contains(string(body), "do not return untracked content") {
		t.Fatal("preview disclosed an untracked file body")
	}

	backupPath := filepath.Join(t.TempDir(), "private.db")
	if err := s.st.Backup(t.Context(), backupPath); err != nil {
		t.Fatal(err)
	}
	backup, err := os.ReadFile(backupPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sess.CWD, "private.db"), backup, 0o600); err != nil {
		t.Fatal(err)
	}
	run("add", "--", "private.db")
	stagedBackup := request("&includeDiffPreview=1", "owner-token")
	stagedBackupBody, err := io.ReadAll(stagedBackup.Body)
	stagedBackup.Body.Close()
	if err != nil {
		t.Fatal(err)
	}
	if stagedBackup.StatusCode != http.StatusForbidden {
		t.Fatalf("staged database backup preview status=%d, want 403; body=%s", stagedBackup.StatusCode, stagedBackupBody)
	}
}

func TestGitStatusDiffPreviewDoesNotReadDuringConflicts(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not found in PATH")
	}
	s := newTestServer(t, 2, time.Second)
	s.token = "synthetic-admin"
	if err := s.st.SeedAPIToken(t.Context(), "owner", "read", hashToken("owner-token")); err != nil {
		t.Fatal(err)
	}
	sess, err := s.st.CreateTemporarySession(t.Context(), "git-diff-conflict", "request", t.TempDir(), "test", "model", "owner")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(sess.CWD, 0o755); err != nil {
		t.Fatal(err)
	}
	run := func(args ...string) {
		t.Helper()
		cmd := exec.CommandContext(t.Context(), "git", args...)
		cmd.Dir = sess.CWD
		if output, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v: %s", args, err, output)
		}
	}
	write := func(contents string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(sess.CWD, "conflict.txt"), []byte(contents), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	run("init")
	run("config", "user.email", "test@example.invalid")
	run("config", "user.name", "test")
	branchCmd := exec.CommandContext(t.Context(), "git", "branch", "--show-current")
	branchCmd.Dir = sess.CWD
	branchOutput, err := branchCmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	baseBranch := strings.TrimSpace(string(branchOutput))
	write("base\n")
	run("add", "--", "conflict.txt")
	run("commit", "-m", "base")
	run("branch", "other")
	write("main side secret\n")
	run("add", "--", "conflict.txt")
	run("commit", "-m", "main change")
	run("checkout", "other")
	write("other side secret\n")
	run("add", "--", "conflict.txt")
	run("commit", "-m", "other change")
	cmd := exec.CommandContext(t.Context(), "git", "merge", baseBranch)
	cmd.Dir = sess.CWD
	if output, err := cmd.CombinedOutput(); err == nil {
		t.Fatalf("git merge unexpectedly succeeded: %s", output)
	}

	ts := httptest.NewServer(s.handler())
	defer ts.Close()
	query := "/api/v1/git/status?cwd=" + url.QueryEscape(sess.CWD) + "&sessionID=" + url.QueryEscape(sess.ID) + "&includeDiffPreview=1"
	req, err := http.NewRequest(http.MethodGet, ts.URL+query, nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer owner-token")
	resp, err := ts.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("conflicted preview status=%d body=%s", resp.StatusCode, body)
	}
	var result struct {
		DiffPreview struct {
			Available bool   `json:"Available"`
			Reason    string `json:"Reason"`
			Files     []any  `json:"Files"`
		} `json:"DiffPreview"`
	}
	if err := json.Unmarshal(body, &result); err != nil {
		t.Fatal(err)
	}
	if result.DiffPreview.Available || result.DiffPreview.Reason == "" || len(result.DiffPreview.Files) != 0 {
		t.Fatalf("conflicted preview should be explicitly unavailable without file hunks: %+v", result.DiffPreview)
	}
	if strings.Contains(string(body), "main side secret") || strings.Contains(string(body), "other side secret") {
		t.Fatalf("conflict hunk content leaked in status response: %s", body)
	}
}
