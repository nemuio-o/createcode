package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/nemuio-o/createcode/internal/agent"
	"github.com/nemuio-o/createcode/internal/provider"
	"github.com/nemuio-o/createcode/internal/run"
	"github.com/nemuio-o/createcode/internal/session"
)

// fakeProvider is an OpenAI-compatible endpoint that records requests and
// answers from a caller-supplied function.
type fakeProvider struct {
	mu       sync.Mutex
	baseURL  string
	requests []provider.ChatRequest
	respond  func(n int, req provider.ChatRequest) provider.ChatResponse
}

func startFakeProvider(t *testing.T, respond func(n int, req provider.ChatRequest) provider.ChatResponse) *fakeProvider {
	t.Helper()
	fp := &fakeProvider{respond: respond}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req provider.ChatRequest
		_ = json.NewDecoder(r.Body).Decode(&req)
		fp.mu.Lock()
		n := len(fp.requests)
		fp.requests = append(fp.requests, req)
		fp.mu.Unlock()
		resp := fp.respond(n, req)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(resp)
	}))
	fp.baseURL = srv.URL
	t.Cleanup(srv.Close)
	return fp
}

func (f *fakeProvider) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.requests)
}

func (f *fakeProvider) first() provider.ChatRequest {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.requests[0]
}

func (f *fakeProvider) last() provider.ChatRequest {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.requests[len(f.requests)-1]
}

func chatText(s string) provider.ChatResponse {
	return provider.ChatResponse{
		Choices: []provider.Choice{{Message: provider.Message{Role: provider.RoleAssistant, Content: s}}},
		Usage:   provider.Usage{PromptTokens: 5, CompletionTokens: 2, TotalTokens: 7},
	}
}

// setRunEnv points the CLI at the fake provider and a temp database/workspace.
func setRunEnv(t *testing.T, baseURL, dir string) string {
	t.Helper()
	db := filepath.Join(dir, "cc.db")
	t.Setenv("CREATECODE_BASE_URL", baseURL)
	t.Setenv("CREATECODE_API_KEY", "test-key")
	t.Setenv("CREATECODE_DB", db)
	t.Setenv("CREATECODE_VERIFY", "")
	return db
}

func runsFromDB(t *testing.T, db string) []run.Run {
	t.Helper()
	st, err := session.Open(db)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ledger, err := run.New(st.DB())
	if err != nil {
		t.Fatal(err)
	}
	runs, err := ledger.ListRuns(context.Background(), 50)
	if err != nil {
		t.Fatal(err)
	}
	return runs
}

func toolNames(req provider.ChatRequest) map[string]bool {
	out := map[string]bool{}
	for _, tl := range req.Tools {
		out[tl.Function.Name] = true
	}
	return out
}

func systemMessage(req provider.ChatRequest) string {
	for _, m := range req.Messages {
		if m.Role == provider.RoleSystem {
			return m.Content
		}
	}
	return ""
}

func fileExistsCommand(name string) string {
	if runtime.GOOS == "windows" {
		return "if exist " + name + " (exit 0) else (exit 1)"
	}
	return "test -f " + name
}

func fileContentCommand(name, content string) string {
	if runtime.GOOS == "windows" {
		return "findstr " + content + " " + name + " >nul"
	}
	return "test \"$(cat " + name + ")\" = \"" + content + "\""
}

func captureStderr(t *testing.T, fn func()) string {
	t.Helper()
	old := os.Stderr
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	os.Stderr = w
	done := make(chan string, 1)
	go func() {
		b, _ := io.ReadAll(r)
		done <- string(b)
	}()
	func() {
		defer func() {
			os.Stderr = old
			_ = w.Close()
		}()
		fn()
	}()
	return <-done
}

func TestRunUnknownMode(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("CREATECODE_DB", filepath.Join(dir, "cc.db"))
	// The mode is validated before config loading, so no API key is needed.
	if err := runCmd([]string{"--cwd", dir, "--mode", "bogus", "hello"}); err == nil {
		t.Fatal("expected an error for an unknown run mode")
	}
	if err := chatCmd([]string{"--cwd", dir, "--mode", "bogus"}); err == nil {
		t.Fatal("expected an error for an unknown chat mode")
	}
}

func TestRunModeToolSelection(t *testing.T) {
	cases := []struct {
		mode      string
		readOnly  bool
		planWrite bool
	}{
		{"ask", true, false}, {"plan", true, true}, {"architect", true, false},
		{"build", false, false}, {"act", false, false}, {"code", false, false},
	}
	for _, tc := range cases {
		t.Run(tc.mode, func(t *testing.T) {
			dir := t.TempDir()
			fp := startFakeProvider(t, func(int, provider.ChatRequest) provider.ChatResponse { return chatText("ok") })
			setRunEnv(t, fp.baseURL, dir)
			if err := runCmd([]string{"--cwd", dir, "--yes", "--mode", tc.mode, "hello"}); err != nil {
				t.Fatal(err)
			}
			names := toolNames(fp.last())
			for _, w := range []string{"write", "edit", "bash"} {
				if tc.readOnly && names[w] {
					t.Fatalf("%s mode exposed mutating tool %q", tc.mode, w)
				}
			}
			if !tc.readOnly && !names["write"] {
				t.Fatalf("%s mode is missing the write tool", tc.mode)
			}
			if names["plan_write"] != tc.planWrite {
				t.Fatalf("%s mode plan_write = %v, want %v (tools: %v)", tc.mode, names["plan_write"], tc.planWrite, names)
			}
		})
	}
}

func TestRunModePromptAndOverride(t *testing.T) {
	dir := t.TempDir()
	fp := startFakeProvider(t, func(int, provider.ChatRequest) provider.ChatResponse { return chatText("ok") })
	setRunEnv(t, fp.baseURL, dir)
	if err := runCmd([]string{"--cwd", dir, "--mode", "plan", "hello"}); err != nil {
		t.Fatal(err)
	}
	if sys := systemMessage(fp.last()); !strings.Contains(sys, "not editing files here") {
		t.Fatalf("plan mode prompt missing: %q", sys)
	}

	dir2 := t.TempDir()
	fp2 := startFakeProvider(t, func(int, provider.ChatRequest) provider.ChatResponse { return chatText("ok") })
	setRunEnv(t, fp2.baseURL, dir2)
	if err := runCmd([]string{"--cwd", dir2, "--mode", "plan", "--system", "CUSTOM-SYSTEM", "hello"}); err != nil {
		t.Fatal(err)
	}
	sys2 := systemMessage(fp2.last())
	if !strings.Contains(sys2, "CUSTOM-SYSTEM") || strings.Contains(sys2, "not editing files here") {
		t.Fatalf("--system must override the mode prompt: %q", sys2)
	}
}

func TestRunGoalMessageAndLedger(t *testing.T) {
	dir := t.TempDir()
	fp := startFakeProvider(t, func(int, provider.ChatRequest) provider.ChatResponse { return chatText("ok") })
	db := setRunEnv(t, fp.baseURL, dir)
	if err := runCmd([]string{"--cwd", dir, "--goal", "fix the parser", "do it"}); err != nil {
		t.Fatal(err)
	}
	found := false
	for _, m := range fp.first().Messages {
		if m.Role == provider.RoleUser && strings.Contains(m.Content, "Objective: fix the parser") {
			found = true
		}
	}
	if !found {
		t.Fatalf("objective missing from the initial message: %+v", fp.first().Messages)
	}
	runs := runsFromDB(t, db)
	if len(runs) != 1 || runs[0].Goal != "fix the parser" {
		t.Fatalf("run ledger = %+v", runs)
	}
}

func TestRunDonePassesImmediately(t *testing.T) {
	dir := t.TempDir()
	fp := startFakeProvider(t, func(int, provider.ChatRequest) provider.ChatResponse { return chatText("done") })
	db := setRunEnv(t, fp.baseURL, dir)
	if err := runCmd([]string{"--cwd", dir, "--yes", "--done", "exit 0", "--audit-cmd", "exit 0", "--max-turns", "5", "go"}); err != nil {
		t.Fatal(err)
	}
	if fp.count() != 1 {
		t.Fatalf("provider calls = %d, want 1", fp.count())
	}
	runs := runsFromDB(t, db)
	if len(runs) != 1 || runs[0].StopReason != stopDone || runs[0].Turns != 1 || runs[0].DoneCmd != "exit 0" || runs[0].MaxTurns != 5 {
		t.Fatalf("run = %+v", runs)
	}
}

func TestRunMaxTurnsStops(t *testing.T) {
	dir := t.TempDir()
	fp := startFakeProvider(t, func(int, provider.ChatRequest) provider.ChatResponse { return chatText("working") })
	db := setRunEnv(t, fp.baseURL, dir)
	if err := runCmd([]string{"--cwd", dir, "--yes", "--done", "exit 1", "--audit-cmd", "exit 0", "--max-turns", "3", "go"}); !errors.Is(err, agent.ErrGoalIncomplete) {
		t.Fatalf("err = %v, want ErrGoalIncomplete", err)
	}
	if fp.count() != 3 {
		t.Fatalf("provider calls = %d, want 3", fp.count())
	}
	runs := runsFromDB(t, db)
	if len(runs) != 3 {
		t.Fatalf("run rows = %d, want 3 (one per turn)", len(runs))
	}
	if runs[0].Status != run.StatusFailed || runs[0].StopReason != stopMaxTurns || runs[0].Turns != 3 || runs[0].MaxTurns != 3 {
		t.Fatalf("newest run = %+v", runs[0])
	}
}

func TestRunAutoContinueUntilDone(t *testing.T) {
	dir := t.TempDir()
	marker := "OK.done"
	// The second request creates the marker, so the completion condition passes
	// only after the second turn.
	fp := startFakeProvider(t, func(n int, _ provider.ChatRequest) provider.ChatResponse {
		if n == 1 {
			_ = os.WriteFile(filepath.Join(dir, marker), []byte("x"), 0o644)
		}
		return chatText("working")
	})
	db := setRunEnv(t, fp.baseURL, dir)
	if err := runCmd([]string{"--cwd", dir, "--yes", "--goal", "create OK", "--done", fileExistsCommand(marker), "--audit-cmd", "exit 0", "--max-turns", "3", "go"}); err != nil {
		t.Fatal(err)
	}
	if fp.count() != 2 {
		t.Fatalf("provider calls = %d, want 2", fp.count())
	}
	runs := runsFromDB(t, db)
	if len(runs) != 2 {
		t.Fatalf("run rows = %d, want 2", len(runs))
	}
	if runs[0].StopReason != stopDone || runs[0].Turns != 2 || runs[0].Goal != "create OK" {
		t.Fatalf("newest run = %+v", runs[0])
	}
}

func TestRunDoneChecksFinalFileContent(t *testing.T) {
	dir := t.TempDir()
	write := func(id, content string) provider.ChatResponse {
		return provider.ChatResponse{Choices: []provider.Choice{{Message: provider.Message{
			Role: provider.RoleAssistant,
			ToolCalls: []provider.ToolCall{{ID: id, Type: "function", Function: provider.FunctionCall{
				Name: "write", Arguments: `{"path":"result.txt","content":"` + content + `"}`,
			}}},
		}}}}
	}
	fp := startFakeProvider(t, func(n int, _ provider.ChatRequest) provider.ChatResponse {
		switch n {
		case 0:
			return write("wrong", "wrong\\n")
		case 1:
			return chatText("first attempt")
		case 2:
			return write("right", "correct\\n")
		default:
			return chatText("finished")
		}
	})
	db := setRunEnv(t, fp.baseURL, dir)
	if err := runCmd([]string{"--cwd", dir, "--yes", "--mode", "build", "--goal", "create the correct result", "--done", fileContentCommand("result.txt", "correct"), "--audit-cmd", "exit 0", "--max-turns", "2", "create result.txt"}); err != nil {
		t.Fatal(err)
	}
	content, err := os.ReadFile(filepath.Join(dir, "result.txt"))
	if err != nil || strings.TrimSpace(string(content)) != "correct" {
		t.Fatalf("result.txt = %q, err=%v", content, err)
	}
	if fp.count() != 4 {
		t.Fatalf("provider calls = %d, want 4", fp.count())
	}
	runs := runsFromDB(t, db)
	if len(runs) != 2 || runs[0].Status != run.StatusCompleted || runs[0].StopReason != stopDone || runs[0].Turns != 2 {
		t.Fatalf("run = %+v", runs)
	}
}

func TestRunDoneChecksMultiFileInvariant(t *testing.T) {
	dir := t.TempDir()
	writePair := func(firstID, secondID, first, second string) provider.ChatResponse {
		return provider.ChatResponse{Choices: []provider.Choice{{Message: provider.Message{
			Role: provider.RoleAssistant,
			ToolCalls: []provider.ToolCall{
				{ID: firstID, Type: "function", Function: provider.FunctionCall{
					Name: "write", Arguments: `{"path":"app.txt","content":"` + first + `"}`,
				}},
				{ID: secondID, Type: "function", Function: provider.FunctionCall{
					Name: "write", Arguments: `{"path":"config.txt","content":"` + second + `"}`,
				}},
			},
		}}}}
	}
	fp := startFakeProvider(t, func(n int, _ provider.ChatRequest) provider.ChatResponse {
		switch n {
		case 0:
			return writePair("app-wrong", "config-wrong", "ready", "stale")
		case 1:
			return chatText("first attempt")
		case 2:
			return writePair("app-right", "config-right", "ready", "current")
		default:
			return chatText("finished")
		}
	})
	db := setRunEnv(t, fp.baseURL, dir)
	done := fileContentCommand("app.txt", "ready") + " && " + fileContentCommand("config.txt", "current")
	if err := runCmd([]string{"--cwd", dir, "--yes", "--mode", "build", "--goal", "keep app and config consistent", "--done", done, "--audit-cmd", "exit 0", "--max-turns", "2", "update both files"}); err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]string{"app.txt": "ready", "config.txt": "current"} {
		content, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil || strings.TrimSpace(string(content)) != want {
			t.Fatalf("%s = %q, err=%v", name, content, err)
		}
	}
	if fp.count() != 4 {
		t.Fatalf("provider calls = %d, want 4", fp.count())
	}
	runs := runsFromDB(t, db)
	if len(runs) != 2 || runs[0].Status != run.StatusCompleted || runs[0].StopReason != stopDone || runs[0].Turns != 2 {
		t.Fatalf("run = %+v", runs)
	}
}

func TestBuiltCLIExecutesBehaviorQualityGate(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module example.invalid/cli-quality\n\ngo 1.27.0\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	testSource := "package main\n\nimport \"testing\"\n\nfunc TestAnswer(t *testing.T) {\n\tif got := answer(); got != \"ready\" {\n\t\tt.Fatalf(\"answer=%q\", got)\n\t}\n}\n"
	if err := os.WriteFile(filepath.Join(dir, "main_test.go"), []byte(testSource), 0o600); err != nil {
		t.Fatal(err)
	}
	write := func(id, content string) provider.ChatResponse {
		arguments, err := json.Marshal(map[string]string{"path": "main.go", "content": content})
		if err != nil {
			t.Fatal(err)
		}
		return provider.ChatResponse{Choices: []provider.Choice{{Message: provider.Message{
			Role: provider.RoleAssistant,
			ToolCalls: []provider.ToolCall{{ID: id, Type: "function", Function: provider.FunctionCall{
				Name: "write", Arguments: string(arguments),
			}}},
		}}}, Usage: provider.Usage{PromptTokens: 5, CompletionTokens: 2, TotalTokens: 7}}
	}
	fp := startFakeProvider(t, func(n int, _ provider.ChatRequest) provider.ChatResponse {
		switch n {
		case 0:
			return write("cli-wrong", "package main\n\nfunc answer() string { return \"stale\" }\n")
		case 1:
			return chatText("first attempt")
		case 2:
			return write("cli-right", "package main\n\nfunc answer() string { return \"ready\" }\n")
		default:
			return chatText("finished")
		}
	})

	_, sourceFile, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller failed")
	}
	repoRoot := filepath.Clean(filepath.Join(filepath.Dir(sourceFile), "..", ".."))
	binaryPath := filepath.Join(t.TempDir(), "createcode")
	if runtime.GOOS == "windows" {
		binaryPath += ".exe"
	}
	build := exec.Command("go", "build", "-o", binaryPath, "./cmd/createcode")
	build.Dir = repoRoot
	if output, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build CLI: %v: %s", err, output)
	}

	db := filepath.Join(dir, "cc.db")
	env := make(map[string]string)
	for _, entry := range os.Environ() {
		key, value, found := strings.Cut(entry, "=")
		if found {
			env[key] = value
		}
	}
	for key, value := range map[string]string{
		"CREATECODE_BASE_URL":    fp.baseURL,
		"CREATECODE_API_KEY":     "test-key",
		"CREATECODE_DB":          db,
		"CREATECODE_MODEL":       "test-model",
		"CREATECODE_PROFILE":     "",
		"CREATECODE_USER_CONFIG": filepath.Join(dir, "missing-config"),
		"CREATECODE_VERIFY":      "",
		"CREATECODE_RETRIES":     "0",
		"CREATECODE_COMPACT":     "0",
	} {
		env[key] = value
	}
	childEnv := make([]string, 0, len(env))
	for key, value := range env {
		childEnv = append(childEnv, key+"="+value)
	}
	cmd := exec.Command(binaryPath, "run", "--cwd", dir, "--yes", "--mode", "build", "--goal", "implement the answer", "--done", "go test ./...", "--audit-cmd", "exit 0", "--max-turns", "2", "implement answer")
	cmd.Dir = repoRoot
	cmd.Env = childEnv
	output, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("built CLI: %v: %s", err, output)
	}
	content, err := os.ReadFile(filepath.Join(dir, "main.go"))
	if err != nil || !strings.Contains(string(content), `return "ready"`) {
		t.Fatalf("main.go=%q err=%v output=%s", content, err, output)
	}
	if fp.count() != 4 {
		t.Fatalf("provider calls=%d, want two bounded turns", fp.count())
	}
	runs := runsFromDB(t, db)
	if len(runs) != 2 || runs[0].Status != run.StatusCompleted || runs[0].StopReason != stopDone || runs[0].Turns != 2 {
		t.Fatalf("runs=%+v", runs)
	}
}

func TestBuiltCLIRecoversProviderDisconnectWithoutDuplicateSideEffect(t *testing.T) {
	dir := t.TempDir()
	var calls atomic.Int32
	writeResponse := provider.ChatResponse{Choices: []provider.Choice{{Message: provider.Message{
		Role: provider.RoleAssistant,
		ToolCalls: []provider.ToolCall{{ID: "built-write-once", Type: "function", Function: provider.FunctionCall{
			Name: "write", Arguments: `{"path":"result.txt","content":"stable"}`,
		}}},
	}}}, Usage: provider.Usage{PromptTokens: 5, CompletionTokens: 2, TotalTokens: 7}}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		n := calls.Add(1) - 1
		if n == 1 {
			connection, _, err := w.(http.Hijacker).Hijack()
			if err != nil {
				t.Errorf("hijack response: %v", err)
				return
			}
			_ = connection.Close()
			return
		}
		w.Header().Set("Content-Type", "application/json")
		if n == 0 {
			_ = json.NewEncoder(w).Encode(writeResponse)
			return
		}
		_ = json.NewEncoder(w).Encode(chatText("finished"))
	}))
	defer server.Close()

	_, sourceFile, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller failed")
	}
	repoRoot := filepath.Clean(filepath.Join(filepath.Dir(sourceFile), "..", ".."))
	binaryPath := filepath.Join(t.TempDir(), "createcode")
	if runtime.GOOS == "windows" {
		binaryPath += ".exe"
	}
	build := exec.Command("go", "build", "-o", binaryPath, "./cmd/createcode")
	build.Dir = repoRoot
	if output, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build CLI: %v: %s", err, output)
	}

	db := filepath.Join(dir, "cc.db")
	env := make(map[string]string)
	for _, entry := range os.Environ() {
		key, value, found := strings.Cut(entry, "=")
		if found {
			env[key] = value
		}
	}
	for key, value := range map[string]string{
		"CREATECODE_BASE_URL":    server.URL,
		"CREATECODE_API_KEY":     "test-key",
		"CREATECODE_DB":          db,
		"CREATECODE_MODEL":       "test-model",
		"CREATECODE_PROFILE":     "",
		"CREATECODE_USER_CONFIG": filepath.Join(dir, "missing-config"),
		"CREATECODE_VERIFY":      "",
		"CREATECODE_RETRIES":     "1",
		"CREATECODE_COMPACT":     "0",
		"CREATECODE_BUDGET":      "",
		"CREATECODE_STEPS":       "",
	} {
		env[key] = value
	}
	childEnv := make([]string, 0, len(env))
	for key, value := range env {
		childEnv = append(childEnv, key+"="+value)
	}
	cmd := exec.Command(binaryPath, "run", "--cwd", dir, "--yes", "--mode", "build", "--done", fileContentCommand("result.txt", "stable"), "--audit-cmd", "exit 0", "--max-turns", "1", "write result.txt")
	cmd.Dir = repoRoot
	cmd.Env = childEnv
	output, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("built CLI: %v: %s", err, output)
	}
	if got := calls.Load(); got != 3 {
		t.Fatalf("provider calls=%d, want 3 (tool response, disconnect, retry)", got)
	}
	content, err := os.ReadFile(filepath.Join(dir, "result.txt"))
	if err != nil || string(content) != "stable" {
		t.Fatalf("result=%q err=%v", content, err)
	}
	runs := runsFromDB(t, db)
	if len(runs) != 1 || runs[0].Status != run.StatusCompleted || runs[0].StopReason != stopDone {
		t.Fatalf("runs=%+v", runs)
	}
	store, err := session.Open(db)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	in, out, err := store.Usage(context.Background(), runs[0].SessionID)
	if err != nil || in != 10 || out != 4 {
		t.Fatalf("known usage=%d/%d err=%v, want 10/4", in, out, err)
	}
	ledger, err := run.New(store.DB())
	if err != nil {
		t.Fatal(err)
	}
	intents, err := ledger.ListIntentsByRun(context.Background(), runs[0].ID, 10)
	if err != nil || len(intents) != 1 || intents[0].Tool != "write" || intents[0].Outcome != "success" {
		t.Fatalf("intents=%+v err=%v", intents, err)
	}
}

func TestBuiltCLIReconcileAfterProcessExitDoesNotReplaySideEffect(t *testing.T) {
	dir := t.TempDir()
	var calls atomic.Int32
	secondRequest := make(chan struct{}, 1)
	release := make(chan struct{})
	var releaseOnce sync.Once
	releaseProvider := func() { releaseOnce.Do(func() { close(release) }) }
	defer releaseProvider()
	writeResponse := provider.ChatResponse{Choices: []provider.Choice{{Message: provider.Message{
		Role: provider.RoleAssistant,
		ToolCalls: []provider.ToolCall{{ID: "crash-write-once", Type: "function", Function: provider.FunctionCall{
			Name: "write", Arguments: `{"path":"result.txt","content":"stable"}`,
		}}},
	}}}, Usage: provider.Usage{PromptTokens: 5, CompletionTokens: 2, TotalTokens: 7}}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		n := calls.Add(1) - 1
		if n == 1 {
			secondRequest <- struct{}{}
			<-release
			return
		}
		w.Header().Set("Content-Type", "application/json")
		if n == 0 {
			_ = json.NewEncoder(w).Encode(writeResponse)
			return
		}
		_ = json.NewEncoder(w).Encode(chatText("finished"))
	}))
	defer server.Close()

	_, sourceFile, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller failed")
	}
	repoRoot := filepath.Clean(filepath.Join(filepath.Dir(sourceFile), "..", ".."))
	binaryPath := filepath.Join(t.TempDir(), "createcode")
	if runtime.GOOS == "windows" {
		binaryPath += ".exe"
	}
	build := exec.Command("go", "build", "-o", binaryPath, "./cmd/createcode")
	build.Dir = repoRoot
	if output, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build CLI: %v: %s", err, output)
	}

	db := filepath.Join(dir, "cc.db")
	env := make(map[string]string)
	for _, entry := range os.Environ() {
		key, value, found := strings.Cut(entry, "=")
		if found {
			env[key] = value
		}
	}
	for key, value := range map[string]string{
		"CREATECODE_BASE_URL":    server.URL,
		"CREATECODE_API_KEY":     "test-key",
		"CREATECODE_DB":          db,
		"CREATECODE_MODEL":       "test-model",
		"CREATECODE_PROFILE":     "",
		"CREATECODE_USER_CONFIG": filepath.Join(dir, "missing-config"),
		"CREATECODE_VERIFY":      "",
		"CREATECODE_RETRIES":     "0",
		"CREATECODE_COMPACT":     "0",
		"CREATECODE_BUDGET":      "",
		"CREATECODE_STEPS":       "",
	} {
		env[key] = value
	}
	childEnv := make([]string, 0, len(env))
	for key, value := range env {
		childEnv = append(childEnv, key+"="+value)
	}
	cmd := exec.Command(binaryPath, "run", "--cwd", dir, "--yes", "--mode", "build", "--done", fileContentCommand("result.txt", "stable"), "--audit-cmd", "exit 0", "--max-turns", "1", "write result.txt")
	cmd.Dir = repoRoot
	cmd.Env = childEnv
	cmd.Stdout = io.Discard
	cmd.Stderr = io.Discard
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	select {
	case <-secondRequest:
	case <-time.After(15 * time.Second):
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		t.Fatal("CLI did not reach the second provider request")
	}
	if err := cmd.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	if err := cmd.Wait(); err == nil {
		t.Fatal("killed CLI exited successfully")
	}
	releaseProvider()
	if got := calls.Load(); got != 2 {
		t.Fatalf("provider calls before recovery=%d, want 2", got)
	}
	content, err := os.ReadFile(filepath.Join(dir, "result.txt"))
	if err != nil || string(content) != "stable" {
		t.Fatalf("result=%q err=%v", content, err)
	}
	runs := runsFromDB(t, db)
	if len(runs) != 1 || runs[0].Status != run.StatusRunning {
		t.Fatalf("pre-reconcile runs=%+v, want one running run", runs)
	}
	store, err := session.Open(db)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.DB().ExecContext(context.Background(), `UPDATE process_lease SET expires_at=0`); err != nil {
		store.Close()
		t.Fatal(err)
	}
	store.Close()

	reconcile := exec.Command(binaryPath, "reconcile")
	reconcile.Dir = repoRoot
	reconcile.Env = childEnv
	output, err := reconcile.CombinedOutput()
	if err != nil || !strings.Contains(string(output), "marked interrupted_unknown: 1 run(s)") {
		t.Fatalf("reconcile err=%v output=%s", err, output)
	}
	orphans := exec.Command(binaryPath, "orphans")
	orphans.Dir = repoRoot
	orphans.Env = childEnv
	output, err = orphans.CombinedOutput()
	if err != nil || !strings.Contains(string(output), "interrupted (unknown) runs: 1") {
		t.Fatalf("orphans err=%v output=%s", err, output)
	}
	runs = runsFromDB(t, db)
	if len(runs) != 1 || runs[0].Status != run.StatusInterrupted {
		t.Fatalf("post-reconcile runs=%+v", runs)
	}
	store, err = session.Open(db)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	ledger, err := run.New(store.DB())
	if err != nil {
		t.Fatal(err)
	}
	intents, err := ledger.ListIntentsByRun(context.Background(), runs[0].ID, 10)
	if err != nil || len(intents) != 1 || intents[0].Tool != "write" || intents[0].Outcome != "success" {
		t.Fatalf("post-reconcile intents=%+v err=%v", intents, err)
	}
}

func TestRunAvoidsIdenticalCopySideEffect(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "source.txt"), []byte("same"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "dest.txt"), []byte("same"), 0o644); err != nil {
		t.Fatal(err)
	}
	fixedTime := time.Unix(456, 0)
	if err := os.Chtimes(filepath.Join(dir, "dest.txt"), fixedTime, fixedTime); err != nil {
		t.Fatal(err)
	}
	copyCall := func(id string) provider.ToolCall {
		return provider.ToolCall{ID: id, Type: "function", Function: provider.FunctionCall{
			Name: "copy", Arguments: `{"from":"source.txt","to":"dest.txt"}`,
		}}
	}
	fp := startFakeProvider(t, func(n int, _ provider.ChatRequest) provider.ChatResponse {
		if n == 0 {
			return provider.ChatResponse{Choices: []provider.Choice{{Message: provider.Message{
				Role:      provider.RoleAssistant,
				ToolCalls: []provider.ToolCall{copyCall("copy-1"), copyCall("copy-2")},
			}}}}
		}
		return chatText("finished")
	})
	db := setRunEnv(t, fp.baseURL, dir)
	if err := runCmd([]string{"--cwd", dir, "--yes", "--mode", "build", "--done", "exit 0", "--audit-cmd", "exit 0", "copy the existing file"}); err != nil {
		t.Fatal(err)
	}
	if fp.count() != 2 {
		t.Fatalf("provider calls = %d, want 2", fp.count())
	}
	info, err := os.Stat(filepath.Join(dir, "dest.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if !info.ModTime().Equal(fixedTime) {
		t.Fatalf("destination was rewritten: modtime=%v, want %v", info.ModTime(), fixedTime)
	}
	runs := runsFromDB(t, db)
	if len(runs) != 1 || runs[0].Status != run.StatusCompleted || runs[0].StopReason != stopDone {
		t.Fatalf("run = %+v", runs)
	}
	st, err := session.Open(db)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ledger, err := run.New(st.DB())
	if err != nil {
		t.Fatal(err)
	}
	intents, err := ledger.ListIntentsByRun(context.Background(), runs[0].ID, 10)
	if err != nil || len(intents) != 2 || intents[0].Outcome != "success" || intents[1].Outcome != "success" {
		t.Fatalf("copy intents = %+v, err=%v", intents, err)
	}
}

func TestRunRetriesProviderDisconnectAfterSideEffect(t *testing.T) {
	dir := t.TempDir()
	var calls atomic.Int32
	writeResponse := provider.ChatResponse{Choices: []provider.Choice{{Message: provider.Message{
		Role: provider.RoleAssistant,
		ToolCalls: []provider.ToolCall{{ID: "write-once", Type: "function", Function: provider.FunctionCall{
			Name: "write", Arguments: `{"path":"result.txt","content":"stable"}`,
		}}},
	}}}, Usage: provider.Usage{PromptTokens: 5, CompletionTokens: 2, TotalTokens: 7}}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := calls.Add(1) - 1
		if n == 1 {
			connection, _, err := w.(http.Hijacker).Hijack()
			if err != nil {
				t.Errorf("hijack response: %v", err)
				return
			}
			_ = connection.Close()
			return
		}
		w.Header().Set("Content-Type", "application/json")
		if n == 0 {
			_ = json.NewEncoder(w).Encode(writeResponse)
			return
		}
		_ = json.NewEncoder(w).Encode(chatText("finished"))
	}))
	defer server.Close()
	setRunEnv(t, server.URL, dir)
	t.Setenv("CREATECODE_RETRIES", "1")
	if err := runCmd([]string{"--cwd", dir, "--yes", "--mode", "build", "--done", "exit 0", "--audit-cmd", "exit 0", "write result.txt"}); err != nil {
		t.Fatal(err)
	}
	if got := calls.Load(); got != 3 {
		t.Fatalf("provider calls = %d, want 3 (tool response, disconnect, retry)", got)
	}
	content, err := os.ReadFile(filepath.Join(dir, "result.txt"))
	if err != nil || string(content) != "stable" {
		t.Fatalf("result = %q, err=%v", content, err)
	}
	runs := runsFromDB(t, filepath.Join(dir, "cc.db"))
	if len(runs) != 1 || runs[0].Status != run.StatusCompleted || runs[0].StopReason != stopDone {
		t.Fatalf("run = %+v", runs)
	}
	store, err := session.Open(filepath.Join(dir, "cc.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	in, out, err := store.Usage(context.Background(), runs[0].SessionID)
	if err != nil || in != 10 || out != 4 {
		t.Fatalf("known usage = %d/%d err=%v, want 10/4 (failed request excluded, warning emitted)", in, out, err)
	}
	ledger, err := run.New(store.DB())
	if err != nil {
		t.Fatal(err)
	}
	intents, err := ledger.ListIntentsByRun(context.Background(), runs[0].ID, 10)
	if err != nil || len(intents) != 1 || intents[0].Tool != "write" || intents[0].Outcome != "success" {
		t.Fatalf("intents = %+v err=%v", intents, err)
	}
}

func TestRunRetriesTruncatedToolResponseWithoutDuplicateSideEffect(t *testing.T) {
	dir := t.TempDir()
	var calls atomic.Int32
	var requestsMu sync.Mutex
	var requests []provider.ChatRequest
	writeResponse := provider.ChatResponse{Choices: []provider.Choice{{Message: provider.Message{
		Role: provider.RoleAssistant,
		ToolCalls: []provider.ToolCall{{ID: "write-after-retry", Type: "function", Function: provider.FunctionCall{
			Name: "write", Arguments: `{"path":"result.txt","content":"stable"}`,
		}}},
	}}}, Usage: provider.Usage{PromptTokens: 5, CompletionTokens: 2, TotalTokens: 7}}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := calls.Add(1) - 1
		var request provider.ChatRequest
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			t.Errorf("decode request %d: %v", n, err)
		} else {
			requestsMu.Lock()
			requests = append(requests, request)
			requestsMu.Unlock()
		}
		if n == 0 {
			payload, err := json.Marshal(writeResponse)
			if err != nil {
				t.Errorf("marshal response: %v", err)
				return
			}
			connection, buffered, err := w.(http.Hijacker).Hijack()
			if err != nil {
				t.Errorf("hijack response: %v", err)
				return
			}
			_, _ = buffered.WriteString("HTTP/1.1 200 OK\r\nContent-Type: application/json\r\nConnection: close\r\n\r\n")
			_, _ = buffered.Write(payload[:len(payload)-1])
			_ = buffered.Flush()
			_ = connection.Close()
			return
		}
		w.Header().Set("Content-Type", "application/json")
		if n == 1 {
			_ = json.NewEncoder(w).Encode(writeResponse)
			return
		}
		_ = json.NewEncoder(w).Encode(chatText("finished"))
	}))
	defer server.Close()
	setRunEnv(t, server.URL, dir)
	t.Setenv("CREATECODE_RETRIES", "1")
	stderr := captureStderr(t, func() {
		if err := runCmd([]string{"--cwd", dir, "--yes", "--mode", "build", "--done", "exit 0", "--audit-cmd", "exit 0", "write result.txt"}); err != nil {
			t.Fatal(err)
		}
	})
	if !strings.Contains(stderr, "warning: token usage could not be determined for one or more requests; reported usage is a lower bound") {
		t.Fatalf("stderr missing unknown-usage warning: %q", stderr)
	}
	if got := calls.Load(); got != 3 {
		t.Fatalf("provider calls = %d, want 3 (truncated tool response, retry, final)", got)
	}
	content, err := os.ReadFile(filepath.Join(dir, "result.txt"))
	if err != nil || string(content) != "stable" {
		t.Fatalf("result = %q, err=%v", content, err)
	}
	runs := runsFromDB(t, filepath.Join(dir, "cc.db"))
	if len(runs) != 1 || runs[0].Status != run.StatusCompleted || runs[0].StopReason != stopDone {
		t.Fatalf("run = %+v", runs)
	}
	store, err := session.Open(filepath.Join(dir, "cc.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	in, out, err := store.Usage(context.Background(), runs[0].SessionID)
	if err != nil || in != 10 || out != 4 {
		t.Fatalf("known usage = %d/%d err=%v, want 10/4", in, out, err)
	}
	ledger, err := run.New(store.DB())
	if err != nil {
		t.Fatal(err)
	}
	intents, err := ledger.ListIntentsByRun(context.Background(), runs[0].ID, 10)
	if err != nil || len(intents) != 1 || intents[0].Tool != "write" || intents[0].Outcome != "success" {
		t.Fatalf("intents = %+v err=%v", intents, err)
	}
	requestsMu.Lock()
	defer requestsMu.Unlock()
	if len(requests) != 3 {
		t.Fatalf("captured requests = %d, want 3", len(requests))
	}
	for _, message := range requests[1].Messages {
		if message.Role == provider.RoleAssistant && len(message.ToolCalls) > 0 || message.Role == provider.RoleTool {
			t.Fatalf("retry request contains failed-response tool history: %+v", requests[1].Messages)
		}
	}
}

func TestRunUsageAggregated(t *testing.T) {
	dir := t.TempDir()
	fp := startFakeProvider(t, func(int, provider.ChatRequest) provider.ChatResponse { return chatText("working") })
	db := setRunEnv(t, fp.baseURL, dir)
	if err := runCmd([]string{"--cwd", dir, "--yes", "--done", "exit 1", "--audit-cmd", "exit 0", "--max-turns", "3", "go"}); !errors.Is(err, agent.ErrGoalIncomplete) {
		t.Fatalf("err = %v, want ErrGoalIncomplete", err)
	}
	runs := runsFromDB(t, db)
	if len(runs) == 0 {
		t.Fatal("no runs recorded")
	}
	st, err := session.Open(db)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	in, out, err := st.Usage(context.Background(), runs[0].SessionID)
	if err != nil {
		t.Fatal(err)
	}
	if in != 15 || out != 6 {
		t.Fatalf("usage = %d/%d, want 15/6 (summed once per turn)", in, out)
	}
}

func TestRunNoDoneSingleTurnCompat(t *testing.T) {
	dir := t.TempDir()
	fp := startFakeProvider(t, func(int, provider.ChatRequest) provider.ChatResponse { return chatText("ok") })
	db := setRunEnv(t, fp.baseURL, dir)
	if err := runCmd([]string{"--cwd", dir, "just once"}); err != nil {
		t.Fatal(err)
	}
	if fp.count() != 1 {
		t.Fatalf("provider calls = %d, want 1", fp.count())
	}
	runs := runsFromDB(t, db)
	if len(runs) != 1 || runs[0].StopReason != stopDone || runs[0].MaxTurns != 1 || runs[0].DoneCmd != "" {
		t.Fatalf("run = %+v", runs)
	}
}

func TestRunSessionModeResume(t *testing.T) {
	dir := t.TempDir()
	fp := startFakeProvider(t, func(int, provider.ChatRequest) provider.ChatResponse { return chatText("ok") })
	db := setRunEnv(t, fp.baseURL, dir)
	if err := runCmd([]string{"--cwd", dir, "--mode", "ask", "hi"}); err != nil {
		t.Fatal(err)
	}
	runs := runsFromDB(t, db)
	if len(runs) != 1 {
		t.Fatalf("runs = %d, want 1", len(runs))
	}
	sessID := runs[0].SessionID

	st, err := session.Open(db)
	if err != nil {
		t.Fatal(err)
	}
	sess, err := st.GetSession(context.Background(), sessID)
	st.Close()
	if err != nil || sess.Mode != "ask" {
		t.Fatalf("stored mode = %q, err = %v", sess.Mode, err)
	}

	if err := runCmd([]string{"--cwd", dir, "--session", sessID, "again"}); err != nil {
		t.Fatal(err)
	}
	if names := toolNames(fp.last()); names["write"] || names["bash"] {
		t.Fatalf("resumed ask session was not read-only: %v", names)
	}
}
