package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/nemuio-o/createcode/internal/agent"
	"github.com/nemuio-o/createcode/internal/provider"
	"github.com/nemuio-o/createcode/internal/tool"
)

type blockingInjectCompleter struct {
	started  chan struct{}
	release  chan struct{}
	calls    int
	messages [][]provider.Message
}

func (c *blockingInjectCompleter) Chat(ctx context.Context, _ string, messages []provider.Message, _ []provider.Tool) (*provider.ChatResponse, error) {
	c.calls++
	copyOfMessages := append([]provider.Message(nil), messages...)
	c.messages = append(c.messages, copyOfMessages)
	if c.calls == 1 {
		close(c.started)
		select {
		case <-c.release:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
		return &provider.ChatResponse{Choices: []provider.Choice{{Message: provider.Message{
			Role:      provider.RoleAssistant,
			ToolCalls: []provider.ToolCall{{ID: "inject-next", Type: "function", Function: provider.FunctionCall{Name: "unknown_probe", Arguments: "{}"}}},
		}}}}, nil
	}
	return &provider.ChatResponse{Choices: []provider.Choice{{Message: provider.Message{Role: provider.RoleAssistant, Content: "done"}}}}, nil
}

func TestReadinessAndStatusRoutes(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	handler := s.handler()

	ready := httptest.NewRecorder()
	handler.ServeHTTP(ready, httptest.NewRequest(http.MethodGet, "/api/v1/ready", nil))
	if ready.Code != http.StatusOK || !strings.Contains(ready.Body.String(), `"ready":true`) {
		t.Fatalf("GET /api/v1/ready = %d %s", ready.Code, ready.Body.String())
	}
	runID, err := s.ledger.AdmitRun(context.Background(), "ses_capacity", "active capacity probe", "build", "/workspace", "", "", "")
	if err != nil {
		t.Fatal(err)
	}
	s.live.Add(runID, "ses_capacity", func() {})
	s.sem <- struct{}{}
	defer func() { <-s.sem }()

	status := httptest.NewRecorder()
	handler.ServeHTTP(status, httptest.NewRequest(http.MethodGet, "/api/v1/status", nil))
	if status.Code != http.StatusOK {
		t.Fatalf("GET /api/v1/status = %d %s", status.Code, status.Body.String())
	}
	var snapshot map[string]json.RawMessage
	if err := json.Unmarshal(status.Body.Bytes(), &snapshot); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"runs", "jobs", "live", "executionCapacity"} {
		if _, ok := snapshot[key]; !ok {
			t.Fatalf("status snapshot omitted %q: %s", key, status.Body.String())
		}
	}
	var capacity executionCapacitySnapshot
	if err := json.Unmarshal(snapshot["executionCapacity"], &capacity); err != nil {
		t.Fatal(err)
	}
	if capacity.Limit != 2 || capacity.Occupied != 1 || capacity.ObservedAt <= 0 || len(capacity.ActiveRuns) != 1 {
		t.Fatalf("execution capacity = %+v, want one occupied slot and one active run", capacity)
	}
	if active := capacity.ActiveRuns[0]; active.RunID != runID || active.SessionID != "ses_capacity" || active.Prompt != "active capacity probe" || active.CWD != "/workspace" {
		t.Fatalf("active run snapshot = %+v, want identifiers and recorded details", active)
	}
}

func TestInjectAndQuestionRoutes(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	handler := s.handler()
	sess, err := s.st.CreateSession(context.Background(), "inject fixture", t.TempDir(), "model")
	if err != nil {
		t.Fatal(err)
	}
	runID, _, err := s.ledger.Begin(context.Background(), sess)
	if err != nil {
		t.Fatal(err)
	}
	s.live.Add(runID, sess, func() {})
	defer s.live.Remove(runID)
	completer := &blockingInjectCompleter{started: make(chan struct{}), release: make(chan struct{})}
	ag := agent.New(completer, "m", "", tool.NewRegistry(), nil)
	s.agents.add(sess, ag)
	defer s.agents.remove(sess)
	agDone := make(chan error, 1)
	go func() { _, runErr := ag.Run(context.Background(), "initial prompt"); agDone <- runErr }()
	<-completer.started
	defer func() {
		select {
		case <-completer.release:
		default:
			close(completer.release)
		}
	}()

	body, err := json.Marshal(injectRequest{Session: sess, RunID: runID, Text: "continue checking"})
	if err != nil {
		t.Fatal(err)
	}
	injected := httptest.NewRecorder()
	injectRequest := httptest.NewRequest(http.MethodPost, "/api/v1/inject", strings.NewReader(string(body)))
	injectRequest.Header.Set("Idempotency-Key", "inject-once")
	handler.ServeHTTP(injected, injectRequest)
	if injected.Code != http.StatusOK || ag.Pending() != 1 {
		t.Fatalf("POST /api/v1/inject = %d %s; pending=%d", injected.Code, injected.Body.String(), ag.Pending())
	}
	duplicate := httptest.NewRecorder()
	duplicateRequest := httptest.NewRequest(http.MethodPost, "/api/v1/inject", strings.NewReader(string(body)))
	duplicateRequest.Header.Set("Idempotency-Key", "inject-once")
	handler.ServeHTTP(duplicate, duplicateRequest)
	if duplicate.Code != http.StatusOK || duplicate.Header().Get("Idempotent-Replay") != "true" || ag.Pending() != 1 {
		t.Fatalf("duplicate POST /api/v1/inject = %d replay=%q pending=%d %s", duplicate.Code, duplicate.Header().Get("Idempotent-Replay"), ag.Pending(), duplicate.Body.String())
	}
	status := httptest.NewRecorder()
	handler.ServeHTTP(status, httptest.NewRequest(http.MethodGet, "/api/v1/operations/inject/inject-once", nil))
	if status.Code != http.StatusOK || !strings.Contains(status.Body.String(), `"state":"response-stored"`) || !strings.Contains(status.Body.String(), `"httpStatus":200`) {
		t.Fatalf("GET injection operation status = %d %s", status.Code, status.Body.String())
	}
	close(completer.release)
	if err := <-agDone; err != nil {
		t.Fatalf("agent completion = %v", err)
	}
	if len(completer.messages) < 2 {
		t.Fatalf("provider calls = %d, want injected follow-up call", len(completer.messages))
	}
	foundInjection := false
	for _, message := range completer.messages[1] {
		if message.Role == provider.RoleUser && message.Content == "continue checking" {
			foundInjection = true
		}
	}
	if !foundInjection {
		t.Fatalf("injected instruction was not sent before the next model call: %+v", completer.messages[1])
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	answers := make(chan [][]string, 1)
	errors := make(chan error, 1)
	go func() {
		got, err := s.asks.Ask(ctx, "ses_questions", []tool.Question{{
			Question: "Proceed?",
			Options:  []tool.QuestionOption{{Label: "Yes"}, {Label: "No"}},
		}})
		answers <- got
		errors <- err
	}()
	id := pendingID(t, s.asks)

	listed := httptest.NewRecorder()
	handler.ServeHTTP(listed, httptest.NewRequest(http.MethodGet, "/api/v1/questions", nil))
	if listed.Code != http.StatusOK || !strings.Contains(listed.Body.String(), `"id":"`+id+`"`) {
		t.Fatalf("GET /api/v1/questions = %d %s", listed.Code, listed.Body.String())
	}

	answerReq := httptest.NewRequest(http.MethodPost, "/api/v1/questions/"+id+"/answer", strings.NewReader(`{"answers":[["Yes"]]}`))
	answered := httptest.NewRecorder()
	handler.ServeHTTP(answered, answerReq)
	if answered.Code != http.StatusOK || !strings.Contains(answered.Body.String(), `"answers":[["Yes"]]`) {
		t.Fatalf("POST /api/v1/questions/{id}/answer = %d %s", answered.Code, answered.Body.String())
	}
	if err := <-errors; err != nil {
		t.Fatal(err)
	}
	if got := <-answers; len(got) != 1 || len(got[0]) != 1 || got[0][0] != "Yes" {
		t.Fatalf("delivered answers = %v", got)
	}
}

func TestGitHubReadRoutesUseInjectedRunner(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	var calls []string
	s.gh = func(_ context.Context, _ string, name string, args ...string) ([]byte, error) {
		if name != "gh" {
			return nil, fmt.Errorf("unexpected command %q", name)
		}
		command := strings.Join(args, " ")
		calls = append(calls, command)
		switch {
		case strings.HasPrefix(command, "issue view "):
			return []byte(`{"number":7,"title":"Synthetic issue","body":"issue body","state":"OPEN","url":"https://example.invalid/issues/7","author":{"login":"tester"},"labels":[{"name":"bug"}]}`), nil
		case strings.HasPrefix(command, "issue list "):
			return []byte(`[{"number":8,"title":"Listed issue","state":"OPEN","url":"https://example.invalid/issues/8"}]`), nil
		case strings.HasPrefix(command, "pr list "):
			return []byte(`[{"number":9,"title":"Listed PR","state":"OPEN","url":"https://example.invalid/pull/9","headRefName":"feature","baseRefName":"main"}]`), nil
		case strings.HasPrefix(command, "pr view "):
			return []byte(`{"number":9,"title":"Synthetic PR","state":"OPEN","url":"https://example.invalid/pull/9","headRefName":"feature","baseRefName":"main","body":"pr body","additions":2,"deletions":1,"changedFiles":1}`), nil
		case strings.HasPrefix(command, "api "):
			return []byte(`[[{"id":17,"path":"src/main.go","line":12,"body":"Fix the nil check","html_url":"https://example.invalid/review/17","user":{"login":"reviewer"}}]]`), nil
		default:
			return nil, fmt.Errorf("unexpected gh args: %s", command)
		}
	}
	handler := s.handler()

	cases := []struct {
		name, target, contains, commandContains string
	}{
		{"issue detail", "/api/v1/github/issue?repo=owner/repo&number=7", `"title":"Synthetic issue"`, "--repo owner/repo"},
		{"issue list", "/api/v1/github/issues?repo=owner/repo&state=open&limit=2", `"title":"Listed issue"`, "--limit 2 --repo owner/repo --state open"},
		{"pull request list", "/api/v1/github/prs?repo=owner/repo&state=open&limit=2", `"title":"Listed PR"`, "--limit 2 --repo owner/repo --state open"},
		{"review comments", "/api/v1/github/pr/comments?repo=owner/repo&number=9", `"body":"Fix the nil check"`, "repos/owner/repo/pulls/9/comments"},
		{"fix prompt", "/api/v1/github/pr/fix-prompt?repo=owner/repo&number=9", "Synthetic PR", "repos/owner/repo/pulls/9/comments"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			callsBefore := len(calls)
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, tc.target, nil))
			if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), tc.contains) {
				t.Fatalf("GET %s = %d %s", tc.target, response.Code, response.Body.String())
			}
			if len(calls) <= callsBefore || !strings.Contains(calls[len(calls)-1], tc.commandContains) {
				t.Fatalf("GitHub command for %s = %q, want fragment %q", tc.target, calls[callsBefore:], tc.commandContains)
			}
		})
	}
	if len(calls) != len(cases)+1 || !strings.Contains(calls[len(calls)-1], "repos/owner/repo/pulls/9/comments") {
		t.Fatalf("GitHub command calls = %q", calls)
	}
	s.gh = func(context.Context, string, string, ...string) ([]byte, error) {
		return []byte("permission denied"), errors.New("offline")
	}
	failed := httptest.NewRecorder()
	handler.ServeHTTP(failed, httptest.NewRequest(http.MethodGet, "/api/v1/github/issues?repo=owner/repo", nil))
	if failed.Code != http.StatusBadGateway || !strings.Contains(failed.Body.String(), "github unavailable") {
		t.Fatalf("GitHub runner failure = %d %s", failed.Code, failed.Body.String())
	}
}

func TestGitHubPRDetailCreateDiffAndReviewRoutes(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	var commands []string
	s.gh = func(_ context.Context, _ string, name string, args ...string) ([]byte, error) {
		if name != "gh" {
			return nil, fmt.Errorf("unexpected command %q", name)
		}
		command := strings.Join(args, " ")
		commands = append(commands, command)
		switch {
		case strings.HasPrefix(command, "pr view 9 "):
			return []byte(`{"number":9,"title":"Synthetic PR","state":"OPEN","url":"https://example.invalid/pull/9","headRefName":"feature","baseRefName":"main","body":"fixture body","additions":2,"deletions":1,"changedFiles":1}`), nil
		case strings.HasPrefix(command, "pr diff 9"):
			return []byte("diff --git a/example.txt b/example.txt\n+fixture change\n"), nil
		case strings.HasPrefix(command, "pr create "):
			return []byte("https://example.invalid/owner/repo/pull/10\n"), nil
		default:
			return nil, fmt.Errorf("unexpected gh args: %s", command)
		}
	}
	ts := httptest.NewServer(s.handler())
	defer ts.Close()

	detail := getJSON(t, ts.URL+"/api/v1/github/pr?repo=owner/repo&number=9")
	if detail["title"] != "Synthetic PR" {
		t.Fatalf("PR detail = %+v", detail)
	}
	diff := getJSON(t, ts.URL+"/api/v1/github/pr/diff?repo=owner/repo&number=9")
	if !strings.Contains(diff["diff"].(string), "fixture change") {
		t.Fatalf("PR diff = %+v", diff)
	}
	review := getJSON(t, ts.URL+"/api/v1/github/pr/review-prompt?repo=owner/repo&number=9")
	if prompt := review["prompt"].(string); !strings.Contains(prompt, "Synthetic PR") || !strings.Contains(prompt, "fixture change") {
		t.Fatalf("review prompt = %+v", review)
	}

	create, err := postIdem(t, ts.URL+"/api/v1/github/pr", `{"repo":"owner/repo","title":"Synthetic create","body":"fixture","base":"main","head":"feature","draft":true}`)
	if err != nil {
		t.Fatal(err)
	}
	defer create.Body.Close()
	var created map[string]string
	if err := json.NewDecoder(create.Body).Decode(&created); err != nil {
		t.Fatal(err)
	}
	if create.StatusCode != http.StatusCreated || created["url"] != "https://example.invalid/owner/repo/pull/10" {
		t.Fatalf("PR create = %d %+v", create.StatusCode, created)
	}
	if len(commands) != 5 {
		t.Fatalf("GitHub calls = %q, want detail + diff + review detail/diff + create", commands)
	}
}

func TestLegacySessionMessagesAndTrashRoutes(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	s.token = "root-token"
	ctx := context.Background()
	root := t.TempDir()
	id, err := s.st.CreateSession(ctx, "compatibility fixture", root, "model/fixture")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.st.AppendMessages(ctx, id, []provider.Message{{Role: provider.RoleUser, Content: "fixture message"}}); err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(s.handler())
	defer ts.Close()
	client := ts.Client()
	request := func(method, path, body, key string) *http.Response {
		t.Helper()
		req, err := http.NewRequest(method, ts.URL+path, strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer root-token")
		if key != "" {
			req.Header.Set("Idempotency-Key", key)
		}
		resp, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		return resp
	}

	legacy := request(http.MethodGet, "/api/v1/session?id="+url.QueryEscape(id), "", "")
	var exported map[string]any
	if err := json.NewDecoder(legacy.Body).Decode(&exported); err != nil {
		t.Fatal(err)
	}
	legacy.Body.Close()
	if legacy.StatusCode != http.StatusOK {
		t.Fatalf("legacy session export = %d %+v", legacy.StatusCode, exported)
	}
	messages := request(http.MethodGet, "/api/v1/sessions/"+id+"/messages", "", "")
	var listed struct {
		Items []map[string]any `json:"items"`
	}
	if err := json.NewDecoder(messages.Body).Decode(&listed); err != nil {
		t.Fatal(err)
	}
	messages.Body.Close()
	if messages.StatusCode != http.StatusOK || len(listed.Items) != 1 {
		t.Fatalf("GET messages = %d %+v", messages.StatusCode, listed)
	}

	trashed := request(http.MethodPost, "/api/v1/sessions/"+id+"/trash", "", "session-trash-fixture")
	trashed.Body.Close()
	if trashed.StatusCode != http.StatusNoContent {
		t.Fatalf("POST session trash = %d", trashed.StatusCode)
	}
	listedTrash := request(http.MethodGet, "/api/v1/trash", "", "")
	if listedTrash.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(listedTrash.Body)
		listedTrash.Body.Close()
		t.Fatalf("GET trash = %d %s", listedTrash.StatusCode, body)
	}
	listedTrash.Body.Close()
	purged := request(http.MethodDelete, "/api/v1/trash", "", "")
	if purged.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(purged.Body)
		purged.Body.Close()
		t.Fatalf("DELETE trash = %d %s", purged.StatusCode, body)
	}
	purged.Body.Close()
}

func TestWorkflowCreateReadAndDeleteRoutes(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	s := newTestServer(t, 2, time.Second)
	s.token = "root-token"
	tsHandler := s.handler()
	request := func(method, path, body, key string) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer root-token")
		if key != "" {
			req.Header.Set("Idempotency-Key", key)
		}
		rec := httptest.NewRecorder()
		tsHandler.ServeHTTP(rec, req)
		return rec
	}
	created := request(http.MethodPost, "/api/v1/workflows", `{"name":"fixture","steps":["echo safe"]}`, "workflow-create-fixture")
	if created.Code != http.StatusCreated || !strings.Contains(created.Body.String(), `"name":"fixture"`) {
		t.Fatalf("POST workflow = %d %s", created.Code, created.Body.String())
	}
	read := request(http.MethodGet, "/api/v1/workflows/fixture", "", "")
	if read.Code != http.StatusOK || !strings.Contains(read.Body.String(), `"echo safe"`) {
		t.Fatalf("GET workflow = %d %s", read.Code, read.Body.String())
	}
	removed := request(http.MethodDelete, "/api/v1/workflows/fixture", "", "")
	if removed.Code != http.StatusNoContent {
		t.Fatalf("DELETE workflow = %d %s", removed.Code, removed.Body.String())
	}
	missing := request(http.MethodGet, "/api/v1/workflows/fixture", "", "")
	if missing.Code != http.StatusNotFound {
		t.Fatalf("GET deleted workflow = %d, want 404", missing.Code)
	}
}

func TestIsolateExecutesSafeCommandInTemporaryWorktree(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not available")
	}
	root := t.TempDir()
	isolateRoot, err := os.MkdirTemp(os.TempDir(), "cci-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(isolateRoot) })
	t.Setenv("CREATECODE_ISOLATE_ROOT", isolateRoot)
	runGit := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = root
		if output, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v: %s", args, err, output)
		}
	}
	runGit("init")
	runGit("config", "user.name", "Synthetic Tester")
	runGit("config", "user.email", "tester@example.invalid")
	if err := os.WriteFile(filepath.Join(root, "fixture.txt"), []byte("inert fixture\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	runGit("add", "fixture.txt")
	runGit("commit", "-m", "fixture")

	s := newTestServer(t, 2, time.Second)
	ts := httptest.NewServer(s.handler())
	defer ts.Close()
	body, err := json.Marshal(map[string]string{"cwd": root, "name": "api-smoke", "command": "echo isolated"})
	if err != nil {
		t.Fatal(err)
	}
	resp, err := postIdem(t, ts.URL+"/api/v1/isolate", string(body))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if runtime.GOOS != "windows" {
		// Strict isolation needs Windows AppContainer; with no
		// normal-privilege fallback the server must refuse.
		if resp.StatusCode != http.StatusNotImplemented {
			data, _ := io.ReadAll(resp.Body)
			t.Fatalf("POST isolate on %s = %d %s, want 501", runtime.GOOS, resp.StatusCode, data)
		}
		return
	}
	var result struct {
		IsError bool   `json:"isError"`
		Output  string `json:"output"`
		Cleaned bool   `json:"cleaned"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusOK || result.IsError || !strings.Contains(result.Output, "isolated") || !result.Cleaned {
		t.Fatalf("POST isolate = %d %+v", resp.StatusCode, result)
	}
}

func TestGitStageRouteStagesOnlyRequestedPath(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not available")
	}
	root := t.TempDir()
	cmd := exec.Command("git", "init", root)
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git init: %v: %s", err, output)
	}
	if err := os.WriteFile(filepath.Join(root, "wanted.txt"), []byte("stage me"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "untouched.txt"), []byte("leave me"), 0o600); err != nil {
		t.Fatal(err)
	}
	s := newTestServer(t, 2, time.Second)
	body, err := json.Marshal(map[string]any{"cwd": root, "paths": []string{"wanted.txt"}})
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, "/api/v1/git/stage", strings.NewReader(string(body)))
	req.Header.Set("Idempotency-Key", "route-stage-test")
	response := httptest.NewRecorder()
	s.handler().ServeHTTP(response, req)
	if response.Code != http.StatusOK {
		t.Fatalf("POST /api/v1/git/stage = %d %s", response.Code, response.Body.String())
	}
	cmd = exec.Command("git", "status", "--porcelain")
	cmd.Dir = root
	output, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	if got := string(output); !strings.Contains(got, "A  wanted.txt") || strings.Contains(got, "A  untouched.txt") {
		t.Fatalf("staged paths = %q", got)
	}
}

func TestGitBranchAndHistoryRoutes(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not available")
	}
	root := t.TempDir()
	runGit := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = root
		if output, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v: %s", args, err, output)
		}
	}
	runGit("init")
	runGit("config", "user.name", "Synthetic Tester")
	runGit("config", "user.email", "tester@example.invalid")
	for index, content := range []string{"first", "second"} {
		if err := os.WriteFile(filepath.Join(root, "history.txt"), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		runGit("add", "history.txt")
		runGit("commit", "-m", []string{"first change", "second change"}[index])
	}
	runGit("branch", "feature/verification")

	query := url.Values{"cwd": []string{root}}
	handler := newTestServer(t, 2, time.Second).handler()
	branches := httptest.NewRecorder()
	handler.ServeHTTP(branches, httptest.NewRequest(http.MethodGet, "/api/v1/git/branches?"+query.Encode(), nil))
	if branches.Code != http.StatusOK {
		t.Fatalf("GET /api/v1/git/branches = %d %s", branches.Code, branches.Body.String())
	}
	var branchResponse struct {
		Items []string `json:"items"`
	}
	if err := json.Unmarshal(branches.Body.Bytes(), &branchResponse); err != nil {
		t.Fatal(err)
	}
	if len(branchResponse.Items) != 2 || !containsString(branchResponse.Items, "feature/verification") {
		t.Fatalf("branch list = %v", branchResponse.Items)
	}

	query.Set("limit", "1")
	history := httptest.NewRecorder()
	handler.ServeHTTP(history, httptest.NewRequest(http.MethodGet, "/api/v1/git/history?"+query.Encode(), nil))
	if history.Code != http.StatusOK {
		t.Fatalf("GET /api/v1/git/history = %d %s", history.Code, history.Body.String())
	}
	var page struct {
		Items []struct {
			Subject string `json:"subject"`
		} `json:"items"`
		NextCursor string `json:"nextCursor"`
	}
	if err := json.Unmarshal(history.Body.Bytes(), &page); err != nil {
		t.Fatal(err)
	}
	if len(page.Items) != 1 || page.Items[0].Subject != "second change" || page.NextCursor != "1" {
		t.Fatalf("first history page = %+v", page)
	}
	query.Set("cursor", page.NextCursor)
	history = httptest.NewRecorder()
	handler.ServeHTTP(history, httptest.NewRequest(http.MethodGet, "/api/v1/git/history?"+query.Encode(), nil))
	if history.Code != http.StatusOK {
		t.Fatalf("GET /api/v1/git/history cursor=1 = %d %s", history.Code, history.Body.String())
	}
	if err := json.Unmarshal(history.Body.Bytes(), &page); err != nil {
		t.Fatal(err)
	}
	if len(page.Items) != 1 || page.Items[0].Subject != "first change" || page.NextCursor != "" {
		t.Fatalf("second history page = %+v", page)
	}
}

func TestGitBranchHistoryRouteIncludesDivergedHeadsAndRejectsInvalidScope(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not available")
	}
	root := t.TempDir()
	runGit := func(args ...string) string {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = root
		output, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v: %s", args, err, output)
		}
		return strings.TrimSpace(string(output))
	}
	commit := func(name, file string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(root, file), []byte(name+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		runGit("add", file)
		runGit("commit", "-q", "-m", name)
	}
	runGit("init", "-q")
	runGit("config", "user.name", "Synthetic Tester")
	runGit("config", "user.email", "tester@example.invalid")
	commit("base", "base.txt")
	baseHash := runGit("rev-parse", "HEAD")
	mainBranch := runGit("branch", "--show-current")
	runGit("checkout", "-q", "-b", "feature/side")
	commit("feature tip", "feature.txt")
	runGit("checkout", "-q", mainBranch)
	commit("main tip", "main.txt")
	runGit("checkout", "-q", "--detach", baseHash)
	commit("remote tip", "remote.txt")
	runGit("update-ref", "refs/remotes/origin/remote-only", "HEAD")
	runGit("checkout", "-q", mainBranch)

	query := url.Values{"cwd": []string{root}}
	handler := newTestServer(t, 2, time.Second).handler()
	request := func() *httptest.ResponseRecorder {
		t.Helper()
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/api/v1/git/history?"+query.Encode(), nil))
		return response
	}
	current := request()
	if current.Code != http.StatusOK {
		t.Fatalf("current history = %d %s", current.Code, current.Body.String())
	}
	var currentPage struct {
		Items []map[string]any `json:"items"`
	}
	if err := json.Unmarshal(current.Body.Bytes(), &currentPage); err != nil {
		t.Fatal(err)
	}
	if len(currentPage.Items) != 2 {
		t.Fatalf("current HEAD history must exclude the other branch tip: %+v", currentPage.Items)
	}

	query.Set("branches", "true")
	query.Set("limit", "3")
	branchPage := request()
	if branchPage.Code != http.StatusOK {
		t.Fatalf("branch history = %d %s", branchPage.Code, branchPage.Body.String())
	}
	var firstPage struct {
		Items []struct {
			Subject     string   `json:"subject"`
			Parents     []string `json:"parents"`
			Decorations string   `json:"decorations"`
		} `json:"items"`
		NextCursor string `json:"nextCursor"`
	}
	if err := json.Unmarshal(branchPage.Body.Bytes(), &firstPage); err != nil {
		t.Fatal(err)
	}
	if len(firstPage.Items) != 3 || firstPage.NextCursor != "3" {
		t.Fatalf("branch history first page = (%d items, next=%q), want 3 items and offset cursor 3: %+v", len(firstPage.Items), firstPage.NextCursor, firstPage)
	}
	query.Set("cursor", firstPage.NextCursor)
	secondPageResponse := request()
	if secondPageResponse.Code != http.StatusOK {
		t.Fatalf("branch history second page = %d %s", secondPageResponse.Code, secondPageResponse.Body.String())
	}
	var secondPage struct {
		Items []struct {
			Subject     string   `json:"subject"`
			Parents     []string `json:"parents"`
			Decorations string   `json:"decorations"`
		} `json:"items"`
		NextCursor string `json:"nextCursor"`
	}
	if err := json.Unmarshal(secondPageResponse.Body.Bytes(), &secondPage); err != nil {
		t.Fatal(err)
	}
	if len(secondPage.Items) != 1 || secondPage.Items[0].Subject != "base" || secondPage.NextCursor != "" {
		t.Fatalf("branch history second page = %+v, want only the shared base and no next cursor", secondPage)
	}
	allItems := append(firstPage.Items, secondPage.Items...)
	bySubject := make(map[string]struct {
		Parents     []string
		Decorations string
	}, len(allItems))
	for _, item := range allItems {
		bySubject[item.Subject] = struct {
			Parents     []string
			Decorations string
		}{Parents: item.Parents, Decorations: item.Decorations}
	}
	mainTip, hasMain := bySubject["main tip"]
	featureTip, hasFeature := bySubject["feature tip"]
	remoteTip, hasRemote := bySubject["remote tip"]
	if len(allItems) != 4 || !hasMain || !hasFeature || !hasRemote ||
		!strings.Contains(mainTip.Decorations, "HEAD -> "+mainBranch) || !strings.Contains(featureTip.Decorations, "feature/side") ||
		!strings.Contains(remoteTip.Decorations, "origin/remote-only") ||
		len(mainTip.Parents) != 1 || len(featureTip.Parents) != 1 || len(remoteTip.Parents) != 1 ||
		mainTip.Parents[0] != baseHash || featureTip.Parents[0] != baseHash || remoteTip.Parents[0] != baseHash {
		t.Fatalf("branch graph must include local and remote decorated tips with their shared base: %+v", allItems)
	}
	query.Set("branches", "not-a-bool")
	if invalid := request(); invalid.Code != http.StatusBadRequest {
		t.Fatalf("invalid branches scope status=%d, want 400: %s", invalid.Code, invalid.Body.String())
	}
}

func containsString(items []string, expected string) bool {
	for _, item := range items {
		if item == expected {
			return true
		}
	}
	return false
}
