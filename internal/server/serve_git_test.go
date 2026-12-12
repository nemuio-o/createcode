package server

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/nemuio-o/createcode/internal/gitops"
)

func TestLockWorkspaceSerializesNonGitDirectory(t *testing.T) {
	s := newTestServer(t, 1, time.Second)
	dir := t.TempDir()
	unlockFirst, err := LockWorkspace(context.Background(), s.st, "", dir)
	if err != nil {
		t.Fatal(err)
	}
	started := make(chan struct{})
	done := make(chan error, 1)
	go func() {
		close(started)
		unlock, err := LockWorkspace(context.Background(), s.st, "", dir)
		if err == nil {
			unlock()
		}
		done <- err
	}()
	<-started
	select {
	case err := <-done:
		unlockFirst()
		t.Fatalf("second workspace lock returned before release: err=%v", err)
	case <-time.After(100 * time.Millisecond):
	}
	unlockFirst()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("second workspace lock did not acquire after first lock was released")
	}
}

func TestGitHTTPStateAndActiveTaskProtection(t *testing.T) {
	dir := t.TempDir()
	for _, args := range [][]string{{"init", "-q"}, {"config", "user.email", "test@example.com"}, {"config", "user.name", "test"}} {
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v %s", err, out)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "a"), []byte("first"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := gitops.Commit(context.Background(), dir, "first"); err != nil {
		t.Fatal(err)
	}
	if err := gitops.CreateBranch(context.Background(), dir, "other", false); err != nil {
		t.Fatal(err)
	}
	s := newTestServer(t, 2, time.Second)
	status, err := gitops.Status(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	action := func(state string) *httptest.ResponseRecorder {
		raw, _ := json.Marshal(map[string]any{"cwd": dir, "action": "switch", "branch": "other", "expectedState": state})
		req := httptest.NewRequest("POST", "/api/v1/git/action", strings.NewReader(string(raw)))
		req.Header.Set("Idempotency-Key", "switch")
		rec := httptest.NewRecorder()
		s.handleGitAction(rec, req)
		return rec
	}
	if rec := action("stale"); rec.Code != 409 || !strings.Contains(rec.Body.String(), "repository state changed") {
		t.Fatalf("stale action %d %s", rec.Code, rec.Body.String())
	}
	sessionID, err := s.st.CreateSession(context.Background(), "active", dir, "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.ledger.EnqueueJob(context.Background(), sessionID, "work", "plan", dir); err != nil {
		t.Fatal(err)
	}
	if rec := action(status.State); rec.Code != 409 || !strings.Contains(rec.Body.String(), "workspace in use") {
		t.Fatalf("active action %d %s", rec.Code, rec.Body.String())
	}
	branch, err := gitops.CurrentBranch(context.Background(), dir)
	if err != nil || branch != status.Branch {
		t.Fatal("active task branch changed")
	}
}

func TestGitActionSwitchAndCommitRoutes(t *testing.T) {
	dir := t.TempDir()
	git := func(args ...string) string {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v failed: %v: %s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	git("init", "-q")
	git("config", "user.email", "fixture@example.invalid")
	git("config", "user.name", "Disposable fixture")
	if err := os.WriteFile(filepath.Join(dir, "README.md"), []byte("fixture\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	git("add", "README.md")
	git("commit", "-m", "initial fixture")
	git("branch", "topic")

	s := newTestServer(t, 2, time.Second)
	ts := httptest.NewServer(s.handler())
	defer ts.Close()
	status, err := gitops.Status(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	actionBody, err := json.Marshal(map[string]any{
		"cwd": dir, "action": "switch", "branch": "topic", "expectedState": status.State,
	})
	if err != nil {
		t.Fatal(err)
	}
	actionReq, err := http.NewRequest(http.MethodPost, ts.URL+"/api/v1/git/action", strings.NewReader(string(actionBody)))
	if err != nil {
		t.Fatal(err)
	}
	actionReq.Header.Set("Content-Type", "application/json")
	actionReq.Header.Set("Idempotency-Key", "switch-topic")
	actionResp, err := http.DefaultClient.Do(actionReq)
	if err != nil {
		t.Fatal(err)
	}
	actionResp.Body.Close()
	if actionResp.StatusCode != http.StatusOK {
		t.Fatalf("git action switch status=%d, want 200", actionResp.StatusCode)
	}
	if branch := git("branch", "--show-current"); branch != "topic" {
		t.Fatalf("current branch=%q, want topic", branch)
	}

	if err := os.WriteFile(filepath.Join(dir, "committed.txt"), []byte("committed through API\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	git("add", "committed.txt")
	commitBody, err := json.Marshal(map[string]string{"cwd": dir, "message": "API commit fixture"})
	if err != nil {
		t.Fatal(err)
	}
	commitReq, err := http.NewRequest(http.MethodPost, ts.URL+"/api/v1/git/commit", strings.NewReader(string(commitBody)))
	if err != nil {
		t.Fatal(err)
	}
	commitReq.Header.Set("Content-Type", "application/json")
	commitReq.Header.Set("Idempotency-Key", "commit-fixture")
	commitResp, err := http.DefaultClient.Do(commitReq)
	if err != nil {
		t.Fatal(err)
	}
	commitResp.Body.Close()
	if commitResp.StatusCode != http.StatusOK {
		t.Fatalf("git commit status=%d, want 200", commitResp.StatusCode)
	}
	if subject := git("log", "-1", "--pretty=%s"); subject != "API commit fixture" {
		t.Fatalf("latest commit subject=%q", subject)
	}
	if state, err := gitops.Status(context.Background(), dir); err != nil || len(state.Files) != 0 {
		t.Fatalf("repository state after commit=%+v err=%v", state, err)
	}
}

func TestGitStageHunksRouteRequiresConfirmationAndStagesSelectedPatch(t *testing.T) {
	dir := t.TempDir()
	git := func(args ...string) string {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v failed: %v: %s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	git("init", "-q")
	git("config", "user.email", "fixture@example.invalid")
	git("config", "user.name", "Disposable fixture")
	lines := make([]string, 30)
	for i := range lines {
		lines[i] = "line-" + strconv.Itoa(i+1)
	}
	if err := os.WriteFile(filepath.Join(dir, "large.txt"), []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	git("add", "large.txt")
	git("commit", "-m", "initial fixture")
	lines[1], lines[27] = "first patch", "second patch"
	if err := os.WriteFile(filepath.Join(dir, "large.txt"), []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	status, err := gitops.Status(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	s := newTestServer(t, 2, time.Second)
	ts := httptest.NewServer(s.handler())
	defer ts.Close()
	doStage := func(key string, confirmed bool, expected string) *http.Response {
		t.Helper()
		body, err := json.Marshal(map[string]any{
			"cwd": dir, "path": "large.txt", "hunks": []int{0}, "expectedState": expected, "confirmed": confirmed,
		})
		if err != nil {
			t.Fatal(err)
		}
		req, err := http.NewRequest(http.MethodPost, ts.URL+"/api/v1/git/stage-hunks", strings.NewReader(string(body)))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Idempotency-Key", key)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		return resp
	}
	resp := doStage("needs-confirmation", false, status.State)
	resp.Body.Close()
	if resp.StatusCode != http.StatusConflict {
		t.Fatalf("unconfirmed stage status=%d, want 409", resp.StatusCode)
	}
	resp = doStage("stale-preview", true, "stale-state")
	resp.Body.Close()
	if resp.StatusCode != http.StatusConflict {
		t.Fatalf("stale stage status=%d, want 409", resp.StatusCode)
	}
	resp = doStage("stage-first-hunk", true, status.State)
	responseBody, err := io.ReadAll(resp.Body)
	resp.Body.Close()
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("confirmed stage status=%d body=%s", resp.StatusCode, responseBody)
	}
	cached := git("diff", "--cached", "--", "large.txt")
	remaining := git("diff", "--", "large.txt")
	if !strings.Contains(cached, "+first patch") || strings.Contains(cached, "+second patch") || !strings.Contains(remaining, "+second patch") {
		t.Fatalf("cached diff must contain only the selected hunk; cached=%s remaining=%s", cached, remaining)
	}
	replayed := doStage("stage-first-hunk", true, status.State)
	replayBody, err := io.ReadAll(replayed.Body)
	replayed.Body.Close()
	if err != nil || replayed.StatusCode != http.StatusOK {
		t.Fatalf("idempotent replay status=%d body=%s err=%v", replayed.StatusCode, replayBody, err)
	}
}

func TestGitStageHunksRouteRefusesActiveWorkspace(t *testing.T) {
	dir := t.TempDir()
	for _, args := range [][]string{{"init", "-q"}, {"config", "user.email", "test@example.com"}, {"config", "user.name", "test"}} {
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte("base\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := gitops.Commit(context.Background(), dir, "base"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte("changed\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	s := newTestServer(t, 2, time.Second)
	sessionID, err := s.st.CreateSession(context.Background(), "active", dir, "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.ledger.EnqueueJob(context.Background(), sessionID, "work", "plan", dir); err != nil {
		t.Fatal(err)
	}
	status, err := gitops.Status(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := json.Marshal(map[string]any{"cwd": dir, "sessionID": sessionID, "path": "a.txt", "hunks": []int{0}, "expectedState": status.State, "confirmed": true})
	req := httptest.NewRequest(http.MethodPost, "/api/v1/git/stage-hunks", strings.NewReader(string(body)))
	req.Header.Set("Idempotency-Key", "active-stage")
	rec := httptest.NewRecorder()
	s.handleGitStageHunks(rec, req)
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "workspace in use") {
		t.Fatalf("active stage status=%d body=%s", rec.Code, rec.Body.String())
	}
	if staged := func() string {
		out, _ := exec.Command("git", "-C", dir, "diff", "--cached").Output()
		return string(out)
	}(); staged != "" {
		t.Fatalf("active workspace unexpectedly staged changes: %s", staged)
	}
}

func TestGitHTTPSwitchConflictRequiresReviewAndNeverDiscardsChanges(t *testing.T) {
	dir := t.TempDir()
	git := func(args ...string) string {
		cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
		if output, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v: %s", args, err, output)
		} else {
			return strings.TrimSpace(string(output))
		}
		return ""
	}
	git("init", "-q")
	git("config", "user.email", "test@example.com")
	git("config", "user.name", "test")
	file := filepath.Join(dir, "shared.txt")
	if err := os.WriteFile(file, []byte("base\n"), 0600); err != nil {
		t.Fatal(err)
	}
	git("add", "shared.txt")
	git("commit", "-m", "base")
	baseBranch := git("branch", "--show-current")
	git("switch", "-c", "conflicting")
	if err := os.WriteFile(file, []byte("branch value\n"), 0600); err != nil {
		t.Fatal(err)
	}
	git("commit", "-am", "conflicting branch content")
	git("switch", baseBranch)
	if err := os.WriteFile(file, []byte("uncommitted local value\n"), 0600); err != nil {
		t.Fatal(err)
	}

	s := newTestServer(t, 2, time.Second)
	s.token = "local-git-review-test-token"
	status, err := gitops.Status(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	request := func(key string, confirmed bool) *httptest.ResponseRecorder {
		t.Helper()
		payload, err := json.Marshal(map[string]any{
			"cwd": dir, "action": "switch", "branch": "conflicting",
			"expectedState": status.State, "confirmed": confirmed,
		})
		if err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequest(http.MethodPost, "/api/v1/git/action", strings.NewReader(string(payload)))
		req.Header.Set("Authorization", "Bearer "+s.token)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Idempotency-Key", key)
		rec := httptest.NewRecorder()
		s.handler().ServeHTTP(rec, req)
		return rec
	}

	review := request("git-switch-review", false)
	if review.Code != http.StatusConflict || !strings.Contains(review.Body.String(), "confirmation required") {
		t.Fatalf("unreviewed switch = %d %s", review.Code, review.Body.String())
	}
	if branch := git("branch", "--show-current"); branch != baseBranch {
		t.Fatalf("unreviewed switch changed branch to %q", branch)
	}
	if content, err := os.ReadFile(file); err != nil || string(content) != "uncommitted local value\n" {
		t.Fatalf("unreviewed switch changed local file: %q, %v", content, err)
	}

	confirmed := request("git-switch-confirmed-conflict", true)
	if confirmed.Code != http.StatusConflict {
		t.Fatalf("conflicting switch after explicit review = %d %s, want 409", confirmed.Code, confirmed.Body.String())
	}
	if branch := git("branch", "--show-current"); branch != baseBranch {
		t.Fatalf("conflicting switch changed branch to %q", branch)
	}
	if content, err := os.ReadFile(file); err != nil || string(content) != "uncommitted local value\n" {
		t.Fatalf("conflicting switch changed local file: %q, %v", content, err)
	}
	if stashes := git("stash", "list"); stashes != "" {
		t.Fatalf("switch silently stashed user data: %s", stashes)
	}
}
