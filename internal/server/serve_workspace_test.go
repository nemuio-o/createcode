package server

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/nemuio-o/createcode/internal/gitops"
	"github.com/nemuio-o/createcode/internal/tool"
)

func TestWorkspaceTreeAndFileBoundaries(t *testing.T) {
	isolateHomeDir(t)
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "src"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(dir, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte("base"), 0o644); err != nil {
		t.Fatal(err)
	}
	s := newTestServer(t, 2, time.Second)
	root := "/api/v1/fs/tree?cwd=" + url.QueryEscape(dir) + "&limit=1"
	w := httptest.NewRecorder()
	s.handler().ServeHTTP(w, httptest.NewRequest("GET", root, nil))
	var page struct {
		Items []workspaceEntry `json:"items"`
		Next  string           `json:"nextCursor"`
		Root  string           `json:"rootPath"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &page); err != nil {
		t.Fatal(err)
	}
	if w.Code != 200 || len(page.Items) != 1 || page.Items[0].Path != "src" || !page.Items[0].Directory || page.Next == "" || page.Root != dir {
		t.Fatalf("tree: %d %s", w.Code, w.Body)
	}
	w = httptest.NewRecorder()
	s.handler().ServeHTTP(w, httptest.NewRequest("GET", root+"&cursor="+url.QueryEscape(page.Next), nil))
	if err := json.Unmarshal(w.Body.Bytes(), &page); err != nil {
		t.Fatal(err)
	}
	if len(page.Items) != 1 || page.Items[0].Path != "a.txt" {
		t.Fatalf("second page: %s", w.Body)
	}
	w = httptest.NewRecorder()
	s.handler().ServeHTTP(w, httptest.NewRequest("GET", "/api/v1/fs/tree?home=1&limit=1", nil))
	var homePage struct {
		Root string `json:"rootPath"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &homePage); err != nil {
		t.Fatal(err)
	}
	expectedHome, err := os.UserHomeDir()
	if err != nil || w.Code != 200 || homePage.Root != expectedHome {
		t.Fatalf("server-home tree root: code=%d root=%q expected=%q err=%v", w.Code, homePage.Root, expectedHome, err)
	}
	w = httptest.NewRecorder()
	s.handler().ServeHTTP(w, httptest.NewRequest("GET", "/api/v1/fs/tree?home=1&cwd="+url.QueryEscape(dir), nil))
	if w.Code != 400 {
		t.Fatalf("ambiguous home and cwd should be rejected, got %d: %s", w.Code, w.Body)
	}
	w = httptest.NewRecorder()
	s.handler().ServeHTTP(w, httptest.NewRequest("GET", root+"&path=..", nil))
	if w.Code == 200 {
		t.Fatal("tree escaped workspace")
	}
	outside := t.TempDir()
	secret := filepath.Join(outside, "outside.txt")
	if err := os.WriteFile(secret, []byte("outside"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(dir, "escape")); err != nil {
		t.Log("symlink case unavailable:", err)
		return
	}
	fileURL := "/api/v1/fs?cwd=" + url.QueryEscape(dir) + "&path=escape/outside.txt"
	w = httptest.NewRecorder()
	s.handler().ServeHTTP(w, httptest.NewRequest("GET", fileURL, nil))
	if w.Code == 200 {
		t.Fatal("read escaped through symlink")
	}
	req := httptest.NewRequest("PUT", fileURL, strings.NewReader("overwritten"))
	req.Header.Set("If-Match", "*")
	w = httptest.NewRecorder()
	s.handler().ServeHTTP(w, req)
	data, _ := os.ReadFile(secret)
	if string(data) != "outside" {
		t.Fatal("write escaped through symlink")
	}
}

func TestChangeItems(t *testing.T) {
	items := changeItems(gitops.ParseStatus(" M a.go\x00?? b.go\x00R  new.go\x00old.go\x00"))
	if len(items) != 3 {
		t.Fatalf("items = %+v", items)
	}
	if items[0].Status != "M" || items[0].Path != "a.go" {
		t.Fatalf("item0 = %+v", items[0])
	}
	if items[1].Status != "??" || items[1].Path != "b.go" {
		t.Fatalf("item1 = %+v", items[1])
	}
	if items[2].Path != "new.go" {
		t.Fatalf("rename path = %q", items[2].Path)
	}
}

func TestChangesAndDiffEndpoints(t *testing.T) {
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
	if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte("one\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	run("add", ".")
	run("commit", "-m", "init")
	if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte("two\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	s := newTestServer(t, 2, time.Second)
	ts := httptest.NewServer(s.handler())
	defer ts.Close()

	resp, err := http.Get(ts.URL + "/api/v1/changes?cwd=" + dir)
	if err != nil {
		t.Fatal(err)
	}
	var changes struct {
		Items []changeItem `json:"items"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&changes); err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if len(changes.Items) != 1 || changes.Items[0].Path != "a.txt" {
		t.Fatalf("changes = %+v", changes.Items)
	}

	// A new folder is named by its files, with their own letters and spaces; one with many files stays a folder.
	for name, count := range map[string]int{"メモ": 2, "many": 51} {
		if err := os.MkdirAll(filepath.Join(dir, name, "sub dir"), 0o755); err != nil {
			t.Fatal(err)
		}
		for i := range count {
			if err := os.WriteFile(filepath.Join(dir, name, "sub dir", fmt.Sprintf("手順 %d.md", i)), []byte("x\n"), 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
	resp, err = http.Get(ts.URL + "/api/v1/changes?cwd=" + url.QueryEscape(dir))
	if err != nil {
		t.Fatal(err)
	}
	changes.Items = nil
	if err := json.NewDecoder(resp.Body).Decode(&changes); err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	want := []changeItem{{"M", "a.txt"}, {"??", "many/"}, {"??", "メモ/sub dir/手順 0.md"}, {"??", "メモ/sub dir/手順 1.md"}}
	if !slices.Equal(changes.Items, want) {
		t.Fatalf("changes = %+v, want %+v", changes.Items, want)
	}

	// Git warns about line endings on stderr; the diff holds the diff alone.
	run("config", "core.autocrlf", "true")
	resp, err = http.Get(ts.URL + "/api/v1/diff?cwd=" + dir)
	if err != nil {
		t.Fatal(err)
	}
	var diff struct {
		Diff string `json:"diff"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&diff); err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if !strings.HasPrefix(diff.Diff, "diff --git a/a.txt") {
		t.Fatalf("diff = %q", diff.Diff)
	}
}

func TestChangesAndDiffOnNonGitWorkspaceDoNotLeakGitOutput(t *testing.T) {
	dir := t.TempDir()
	s := newTestServer(t, 2, time.Second)
	ts := httptest.NewServer(s.handler())
	defer ts.Close()
	for _, path := range []string{"/api/v1/changes?cwd=" + url.QueryEscape(dir), "/api/v1/diff?cwd=" + url.QueryEscape(dir)} {
		resp, err := http.Get(ts.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		var problem struct {
			Title  string `json:"title"`
			Detail string `json:"detail"`
		}
		if err := json.NewDecoder(resp.Body).Decode(&problem); err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusBadRequest || problem.Title != "not a git repository" {
			t.Fatalf("%s: %d %+v", path, resp.StatusCode, problem)
		}
		if strings.Contains(problem.Detail, "fatal:") || strings.Contains(problem.Detail, dir) {
			t.Fatalf("%s leaked git output: %q", path, problem.Detail)
		}
	}
}

func TestGitReadEndpointsOnNonGitWorkspaceReturnSafeSpecificProblem(t *testing.T) {
	dir := t.TempDir()
	s := newTestServer(t, 2, time.Second)
	ts := httptest.NewServer(s.handler())
	defer ts.Close()
	for _, endpoint := range []string{"status", "branches", "history"} {
		resp, err := http.Get(ts.URL + "/api/v1/git/" + endpoint + "?cwd=" + url.QueryEscape(dir))
		if err != nil {
			t.Fatal(err)
		}
		var problem struct {
			Title  string `json:"title"`
			Detail string `json:"detail"`
		}
		if err := json.NewDecoder(resp.Body).Decode(&problem); err != nil {
			resp.Body.Close()
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusBadRequest || problem.Title != "not a git repository" || problem.Detail != "this workspace is not a git repository" {
			t.Fatalf("/git/%s: status=%d problem=%+v", endpoint, resp.StatusCode, problem)
		}
		if strings.Contains(problem.Detail, dir) || strings.Contains(problem.Detail, "fatal:") {
			t.Fatalf("/git/%s leaked workspace or git output: %+v", endpoint, problem)
		}
	}
}

func TestWorkspaceGitRequestDoesNotReportCancelledRequestAsGitFailure(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	request := httptest.NewRequest(http.MethodGet, "/api/v1/changes", nil).WithContext(ctx)
	response := httptest.NewRecorder()
	if _, ok := runWorkspaceGitRequest(response, request, t.TempDir(), "git status --porcelain"); ok {
		t.Fatal("cancelled request unexpectedly completed")
	}
	if response.Body.Len() != 0 {
		t.Fatalf("cancelled request wrote a response: %s", response.Body.String())
	}

	if finishWorkspaceGitRequest(response, request, tool.Result{}, context.Canceled) {
		t.Fatal("cancelled command unexpectedly completed")
	}
	if response.Body.Len() != 0 {
		t.Fatalf("cancelled command wrote a response: %s", response.Body.String())
	}
}

func TestWorkspaceGitInvocationFailureDiagnosticIsRouteSpecificAndRedacted(t *testing.T) {
	request := httptest.NewRequest(http.MethodGet, "/api/v1/diff?cwd=C:/private/workspace", nil)
	request.Pattern = "/api/v1/diff"
	err := &tool.ShellProcessError{Stage: "assign_job", Err: fmt.Errorf("private workspace path: %w", syscall.Errno(5))}
	diagnostic := workspaceGitInvocationFailureDiagnostic(request, "req-safe-1", err)
	for _, want := range []string{"requestId=req-safe-1", "method=GET", "route=diff", "stage=assign_job", "osErrno=5"} {
		if !strings.Contains(diagnostic, want) {
			t.Fatalf("diagnostic %q does not include %q", diagnostic, want)
		}
	}
	for _, secret := range []string{"private", "C:/private/workspace", "assign process to shell job"} {
		if strings.Contains(diagnostic, secret) {
			t.Fatalf("diagnostic leaked %q: %s", secret, diagnostic)
		}
	}
	requestID := safeWorkspaceGitRequestID("bad\nrequest-id")
	if requestID != "invalid" {
		t.Fatalf("unsafe request ID = %q, want invalid", requestID)
	}
}

func TestWorkspaceGitCommandFailureDiagnosticIsRouteSpecificAndRedacted(t *testing.T) {
	request := httptest.NewRequest(http.MethodGet, "/api/v1/changes?cwd=C:/private/workspace", nil)
	request.Pattern = "/api/v1/changes"
	result := tool.Result{
		IsError:  true,
		ExitCode: 128,
		Output:   "fatal: remote https://user:secret@example.test/private/repo.git",
		Stderr:   "C:/private/workspace/.git/index.lock: permission denied",
	}
	diagnostic := workspaceGitCommandFailureDiagnostic(request, "req-safe-2", result)
	for _, want := range []string{"requestId=req-safe-2", "method=GET", "route=changes", "stage=git_exit", "exitCode=128"} {
		if !strings.Contains(diagnostic, want) {
			t.Fatalf("diagnostic %q does not include %q", diagnostic, want)
		}
	}
	for _, secret := range []string{"secret", "private", "example.test", "permission denied", "https://"} {
		if strings.Contains(diagnostic, secret) {
			t.Fatalf("diagnostic leaked %q: %s", secret, diagnostic)
		}
	}
}
