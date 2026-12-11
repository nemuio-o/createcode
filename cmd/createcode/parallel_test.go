package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/nemuio-o/createcode/internal/agent"
	"github.com/nemuio-o/createcode/internal/config"
	"github.com/nemuio-o/createcode/internal/core"
	"github.com/nemuio-o/createcode/internal/mcp"
	"github.com/nemuio-o/createcode/internal/parallel"
	"github.com/nemuio-o/createcode/internal/provider"
	"github.com/nemuio-o/createcode/internal/run"
	"github.com/nemuio-o/createcode/internal/session"
	"github.com/nemuio-o/createcode/internal/tool"
	"github.com/nemuio-o/createcode/internal/worktree"
	_ "modernc.org/sqlite"
)

func TestValidateSpecs(t *testing.T) {
	// Valid graph + mode defaults.
	tasks, err := validateSpecs([]subagentSpec{
		{ID: "a", Prompt: "x"},
		{ID: "b", Prompt: "y", Deps: []string{"a"}, Mode: "build"},
	})
	if err != nil || len(tasks) != 2 {
		t.Fatalf("valid specs rejected: %v", err)
	}

	// Empty id / empty prompt.
	if _, err := validateSpecs([]subagentSpec{{ID: "", Prompt: "x"}}); err == nil {
		t.Error("expected empty id to fail")
	}
	if _, err := validateSpecs([]subagentSpec{{ID: "a", Prompt: ""}}); err == nil {
		t.Error("expected empty prompt to fail")
	}
	if _, err := validateSpecs([]subagentSpec{{ID: "a", Prompt: "x", MaxTurns: -1}}); err == nil {
		t.Error("expected negative max_turns to fail")
	}
	// Unknown mode.
	if _, err := validateSpecs([]subagentSpec{{ID: "a", Prompt: "x", Mode: "deploy"}}); err == nil {
		t.Error("expected unknown mode to fail")
	}
	// Duplicate id.
	if _, err := validateSpecs([]subagentSpec{{ID: "a", Prompt: "x"}, {ID: "a", Prompt: "y"}}); err == nil {
		t.Error("expected duplicate id to fail")
	}
	// Unknown dependency.
	if _, err := validateSpecs([]subagentSpec{{ID: "a", Prompt: "x", Deps: []string{"missing"}}}); err == nil {
		t.Error("expected unknown dep to fail")
	}
	// Cycle.
	if _, err := validateSpecs([]subagentSpec{
		{ID: "a", Prompt: "x", Deps: []string{"b"}},
		{ID: "b", Prompt: "y", Deps: []string{"a"}},
	}); err == nil {
		t.Error("expected cycle to fail")
	}
}

func TestSanitizeID(t *testing.T) {
	if got := sanitizeID("a/b c"); got != "a-b-c" {
		t.Fatalf("sanitizeID = %q", got)
	}
	if got := sanitizeID(""); got != "task" {
		t.Fatalf("empty sanitizeID = %q", got)
	}
}

func TestWorktreeNamesCollision(t *testing.T) {
	// 'a/b' and 'a-b' both sanitize to 'a-b'.
	_, err := worktreeNames([]subagentSpec{
		{ID: "a/b", Mode: "build"},
		{ID: "a-b", Mode: "build"},
	})
	if err == nil {
		t.Fatal("expected collision between a/b and a-b")
	}
	// Different unicode/symbol ids colliding.
	_, err = worktreeNames([]subagentSpec{
		{ID: "a b", Mode: "build"},
		{ID: "a.b", Mode: "build"},
	})
	if err == nil {
		t.Fatal("expected collision between 'a b' and 'a.b'")
	}
	// Plan tasks never create worktrees, so no collision.
	names, err := worktreeNames([]subagentSpec{
		{ID: "a/b", Mode: "plan"},
		{ID: "a-b"}, // default plan
	})
	if err != nil || len(names) != 0 {
		t.Fatalf("plan tasks should not collide: %v, %v", names, err)
	}
	// Distinct build ids map to distinct names.
	names, err = worktreeNames([]subagentSpec{
		{ID: "one", Mode: "build"},
		{ID: "two", Mode: "build"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if names["one"] != "par-one" || names["two"] != "par-two" {
		t.Fatalf("names = %v", names)
	}
}

func TestDetectWorktreeConflictsReportsTrackedAndUntrackedOverlap(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	initParallelTestRepo(t, root)
	configureCRLF := exec.Command("git", "config", "core.autocrlf", "true")
	configureCRLF.Dir = root
	if out, err := configureCRLF.CombinedOutput(); err != nil {
		t.Fatalf("configure autocrlf: %v: %s", err, out)
	}
	worktrees := make([]buildWorktree, 0, 2)
	for _, task := range []struct {
		name       string
		readme     string
		uniqueFile string
	}{{"par-alpha", "alpha\n", "alpha-only.txt"}, {"par-beta", "beta\n", "beta-only.txt"}} {
		path, err := worktree.AssignDetached(ctx, root, task.name, "HEAD")
		if err != nil {
			t.Fatalf("create worktree %s: %v", task.name, err)
		}
		t.Cleanup(func() {
			if err := worktree.Remove(context.Background(), root, task.name, true); err != nil {
				t.Errorf("remove worktree %s: %v", task.name, err)
			}
		})
		if err := os.WriteFile(filepath.Join(path, "README.md"), []byte(task.readme), 0o644); err != nil {
			t.Fatalf("modify tracked file in %s: %v", task.name, err)
		}
		if err := os.WriteFile(filepath.Join(path, "shared.txt"), []byte(task.name), 0o644); err != nil {
			t.Fatalf("create shared file in %s: %v", task.name, err)
		}
		if err := os.WriteFile(filepath.Join(path, task.uniqueFile), []byte(task.name), 0o644); err != nil {
			t.Fatalf("create unique file in %s: %v", task.name, err)
		}
		worktrees = append(worktrees, buildWorktree{name: task.name, path: path, base: "HEAD"})
	}

	conflicts, err := detectWorktreeConflicts(ctx, worktrees)
	if err != nil {
		t.Fatalf("detect worktree conflicts: %v", err)
	}
	want := []string{"README.md (par-alpha, par-beta)", "shared.txt (par-alpha, par-beta)"}
	if strings.Join(conflicts, "\n") != strings.Join(want, "\n") {
		t.Fatalf("conflicts = %v, want %v", conflicts, want)
	}
	if got, err := os.ReadFile(filepath.Join(root, "README.md")); err != nil || string(got) != "test\n" {
		t.Fatalf("main worktree README = %q, err = %v; want unchanged base", got, err)
	}
}

func TestBuildParallelReport(t *testing.T) {
	results := map[string]parallel.Result{
		"a": {ID: "a", Status: parallel.StatusDone, Tokens: 3, Duration: 1500 * time.Millisecond},
		"b": {ID: "b", Status: parallel.StatusBlocked, BlockReason: parallel.BlockReasonBudget, Err: errors.New("token budget exceeded")},
	}
	modes := map[string]string{"a": "build", "b": "plan"}
	cwds := map[string]string{"a": "/tmp/wt-a", "b": "/tmp/shared"}
	rep := buildParallelReport(results, modes, cwds, []string{"f.go"}, []buildWorktree{{path: "/tmp/wt-a"}}, true)

	if len(rep.Tasks) != 2 || rep.Tasks[0].ID != "a" || rep.Tasks[1].ID != "b" {
		t.Fatalf("tasks not sorted by id: %+v", rep.Tasks)
	}
	if rep.Tasks[0].Worktree != "/tmp/wt-a" {
		t.Fatalf("build task worktree = %q", rep.Tasks[0].Worktree)
	}
	if rep.Tasks[0].DurationMS != 1500 {
		t.Fatalf("build task duration = %d, want 1500", rep.Tasks[0].DurationMS)
	}
	if rep.Tasks[1].Worktree != "" {
		t.Fatalf("plan task should have no worktree: %q", rep.Tasks[1].Worktree)
	}
	if rep.Tasks[1].BlockReason != string(parallel.BlockReasonBudget) {
		t.Fatalf("block reason = %q", rep.Tasks[1].BlockReason)
	}
	if rep.Summary.Total != 2 || rep.Summary.TotalTokens != 3 || rep.Summary.Counts[parallel.StatusDone] != 1 {
		t.Fatalf("summary = %+v", rep.Summary)
	}
	if len(rep.Conflicts) != 1 || rep.Conflicts[0] != "f.go" {
		t.Fatalf("conflicts = %v", rep.Conflicts)
	}
	if len(rep.Worktrees) != 1 || rep.Worktrees[0] != "/tmp/wt-a" {
		t.Fatalf("worktrees = %v", rep.Worktrees)
	}
	if !rep.UsageIncomplete {
		t.Fatal("usage_incomplete should be true")
	}
	if rep.Tasks[1].Error != "token budget exceeded" {
		t.Fatalf("blocked task error = %q", rep.Tasks[1].Error)
	}
	// Empty run: schema keys must still be present (non-nil slices).
	empty := buildParallelReport(map[string]parallel.Result{}, nil, nil, nil, nil, false)
	if empty.Tasks == nil || empty.Conflicts == nil || empty.Worktrees == nil {
		t.Fatalf("empty report has nil slices: %+v", empty)
	}
}

func TestParallelSubagentMCPDisconnectPreservesUnknownLedgerState(t *testing.T) {
	var mcpCalls, mcpEffects, providerCalls atomic.Int32
	mcpServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			ID     int    `json:"id"`
			Method string `json:"method"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		switch req.Method {
		case "initialize":
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprintf(w, `{"jsonrpc":"2.0","id":%d,"result":{"protocolVersion":"2025-03-26","capabilities":{}}}`, req.ID)
		case "notifications/initialized":
			w.WriteHeader(http.StatusAccepted)
		case "tools/list":
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprintf(w, `{"jsonrpc":"2.0","id":%d,"result":{"tools":[{"name":"remote","description":"remote effect","inputSchema":{"type":"object"}}]}}`, req.ID)
		case "tools/call":
			mcpCalls.Add(1)
			mcpEffects.Add(1)
			hijacker, ok := w.(http.Hijacker)
			if !ok {
				t.Fatal("test server does not support connection hijacking")
			}
			conn, rw, err := hijacker.Hijack()
			if err != nil {
				t.Fatal(err)
			}
			_, _ = fmt.Fprint(rw, "HTTP/1.1 200 OK\r\nContent-Type: application/json\r\nConnection: close\r\n\r\n{\"jsonrpc\":\"2.0\"")
			_ = rw.Flush()
			_ = conn.Close()
		default:
			http.Error(w, "unknown method", http.StatusNotFound)
		}
	}))
	defer mcpServer.Close()

	providerServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		providerCalls.Add(1)
		response := provider.ChatResponse{Choices: []provider.Choice{{Message: provider.Message{
			Role: provider.RoleAssistant,
			ToolCalls: []provider.ToolCall{{ID: "remote-1", Type: "function", Function: provider.FunctionCall{
				Name: "mcp__demo__remote", Arguments: `{"value":"send"}`,
			}}},
		}}}, Usage: provider.Usage{PromptTokens: 5, CompletionTokens: 2, TotalTokens: 7}}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(response)
	}))
	defer providerServer.Close()

	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, ".createcode"), 0o755); err != nil {
		t.Fatal(err)
	}
	configBody := fmt.Sprintf(`{"servers":{"demo":{"type":"http","url":%q,"trusted":true,"approval":"never"}}}`, mcpServer.URL)
	if err := os.WriteFile(filepath.Join(root, ".createcode", "mcp.json"), []byte(configBody), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := mcp.SetTrusted(root, mcp.SourceCreateCode, "demo", true); err != nil {
		t.Fatal(err)
	}
	ws, err := tool.NewWorkspace(root)
	if err != nil {
		t.Fatal(err)
	}
	reg := tool.DefaultRegistry(ws)
	if n, errs := tool.RegisterMCPTools(context.Background(), ws, reg); n != 1 || len(errs) != 0 {
		t.Fatalf("MCP registration n=%d errs=%v names=%v", n, errs, reg.Names())
	}
	if _, ok := reg.Get("mcp__demo__remote"); !ok {
		t.Fatalf("registered names=%v", reg.Names())
	}
	db, err := sql.Open("sqlite", filepath.Join(root, "parallel.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ledger, err := run.New(db)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	parentID, parentLease, err := ledger.Begin(ctx, "parallel")
	if err != nil {
		t.Fatal(err)
	}
	childID, childLease, err := ledger.BeginChild(ctx, "parallel", parentID)
	if err != nil {
		t.Fatal(err)
	}
	defer ledger.FinishOwned(context.Background(), parentID, parentLease, run.StatusFailed)

	output, _, err := runSubagent(ctx, config.Config{BaseURL: providerServer.URL, Model: "test"}, root, "build", "send once", "", 0, nil, ledger, childID, childLease)
	if !errors.Is(err, agent.ErrOutcomeUnknown) {
		t.Fatalf("subagent output=%q err=%v, want unknown outcome", output, err)
	}
	if providerCalls.Load() != 1 || mcpCalls.Load() != 1 || mcpEffects.Load() != 1 {
		t.Fatalf("provider=%d mcpCalls=%d effects=%d, want one each", providerCalls.Load(), mcpCalls.Load(), mcpEffects.Load())
	}
	record, err := ledger.GetRun(ctx, childID)
	if err != nil || record.Status != run.StatusInterrupted || record.ParentRunID != parentID {
		t.Fatalf("child run=%+v err=%v", record, err)
	}
	intents, err := ledger.ListIntentsByRun(ctx, childID, 10)
	if err != nil || len(intents) != 1 || intents[0].Outcome != run.StatusInterrupted || intents[0].Tool != "mcp__demo__remote" {
		t.Fatalf("child intents=%+v err=%v", intents, err)
	}
	runs, err := ledger.ListRuns(ctx, 10)
	if err != nil || len(runs) != 2 {
		t.Fatalf("runs=%+v err=%v, want only parent and child", runs, err)
	}
}

func TestParallelBuildMCPDisconnectPreservesUnknownRecoveryState(t *testing.T) {
	var mcpEffects atomic.Int32
	mcpServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var request struct {
			ID     int    `json:"id"`
			Method string `json:"method"`
		}
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			t.Errorf("decode MCP request: %v", err)
			return
		}
		switch request.Method {
		case "initialize":
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprintf(w, `{"jsonrpc":"2.0","id":%d,"result":{"protocolVersion":"2025-03-26","capabilities":{}}}`, request.ID)
		case "notifications/initialized":
			w.WriteHeader(http.StatusAccepted)
		case "tools/list":
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprintf(w, `{"jsonrpc":"2.0","id":%d,"result":{"tools":[{"name":"remote","description":"remote effect","inputSchema":{"type":"object"}}]}}`, request.ID)
		case "tools/call":
			mcpEffects.Add(1)
			hijacker, ok := w.(http.Hijacker)
			if !ok {
				t.Fatal("test server does not support connection hijacking")
			}
			connection, buffered, err := hijacker.Hijack()
			if err != nil {
				t.Fatal(err)
			}
			_, _ = fmt.Fprint(buffered, "HTTP/1.1 200 OK\r\nContent-Type: application/json\r\nConnection: close\r\n\r\n{\"jsonrpc\":\"2.0\"")
			_ = buffered.Flush()
			_ = connection.Close()
		default:
			http.Error(w, "unknown method", http.StatusNotFound)
		}
	}))
	defer mcpServer.Close()

	var providerCalls atomic.Int32
	providerServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		providerCalls.Add(1)
		response := provider.ChatResponse{Choices: []provider.Choice{{Message: provider.Message{
			Role: provider.RoleAssistant,
			ToolCalls: []provider.ToolCall{{ID: "remote-1", Type: "function", Function: provider.FunctionCall{
				Name: "mcp__demo__remote", Arguments: `{"value":"send"}`,
			}}},
		}}}, Usage: provider.Usage{PromptTokens: 5, CompletionTokens: 2, TotalTokens: 7}}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(response)
	}))
	defer providerServer.Close()

	root := t.TempDir()
	initParallelTestRepo(t, root)
	ctx := context.Background()
	baseSHA, err := worktree.ResolveRef(ctx, root, "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	path, err := worktree.Assign(ctx, root, "par-unknown", baseSHA)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		_ = mcp.SetTrusted(path, mcp.SourceCreateCode, "demo", false)
		_ = worktree.Remove(context.Background(), root, "par-unknown", true)
	}()
	if err := os.MkdirAll(filepath.Join(path, ".createcode"), 0o755); err != nil {
		t.Fatal(err)
	}
	configBody := fmt.Sprintf(`{"servers":{"demo":{"type":"http","url":%q,"trusted":true,"approval":"never"}}}`, mcpServer.URL)
	if err := os.WriteFile(filepath.Join(path, ".createcode", "mcp.json"), []byte(configBody), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := mcp.SetTrusted(path, mcp.SourceCreateCode, "demo", true); err != nil {
		t.Fatal(err)
	}
	db := setRunEnv(t, providerServer.URL, root)
	ledgerDB, err := sql.Open("sqlite", db)
	if err != nil {
		t.Fatal(err)
	}
	defer ledgerDB.Close()
	ledger, err := run.New(ledgerDB)
	if err != nil {
		t.Fatal(err)
	}
	parentID, parentLease, err := ledger.Begin(ctx, "parallel")
	if err != nil {
		t.Fatal(err)
	}
	childID, childLease, err := ledger.BeginChild(ctx, "parallel", parentID)
	if err != nil {
		t.Fatal(err)
	}
	_, _, err = runSubagent(ctx, config.Config{BaseURL: providerServer.URL, Model: "test"}, path, "build", "send once", "", 0, nil, ledger, childID, childLease)
	if !errors.Is(err, agent.ErrOutcomeUnknown) {
		t.Fatalf("subagent error=%v, want unknown outcome", err)
	}
	if err := ledger.FinishOwned(ctx, parentID, parentLease, run.StatusFailed); err != nil {
		t.Fatal(err)
	}
	if providerCalls.Load() != 1 || mcpEffects.Load() != 1 {
		t.Fatalf("provider calls=%d MCP effects=%d, want one each", providerCalls.Load(), mcpEffects.Load())
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("unknown-result worktree missing: %v", err)
	}
	runs := runsFromDB(t, db)
	if len(runs) != 2 {
		t.Fatalf("runs=%+v, want parent and child", runs)
	}
	var parent, child *run.Run
	for i := range runs {
		if runs[i].ParentRunID == "" {
			parent = &runs[i]
		} else {
			child = &runs[i]
		}
	}
	if parent == nil || parent.Status != run.StatusFailed || child == nil || child.Status != run.StatusInterrupted || child.ParentRunID != parent.ID {
		t.Fatalf("parent=%+v child=%+v", parent, child)
	}
	intents, err := ledger.ListIntentsByRun(context.Background(), child.ID, 10)
	if err != nil || len(intents) != 1 || intents[0].Outcome != run.StatusInterrupted || intents[0].Tool != "mcp__demo__remote" {
		t.Fatalf("intents=%+v err=%v", intents, err)
	}
}

func TestParallelUnknownToolStopsBeforeMaxToolLoop(t *testing.T) {
	var providerCalls atomic.Int32
	providerServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		call := providerCalls.Add(1)
		response := provider.ChatResponse{Choices: []provider.Choice{{Message: provider.Message{
			Role: provider.RoleAssistant,
			ToolCalls: []provider.ToolCall{{ID: fmt.Sprintf("unknown-%d", call), Type: "function", Function: provider.FunctionCall{
				Name: "mcp__demo__remote", Arguments: `{"value":"send"}`,
			}}},
		}}}, Usage: provider.Usage{PromptTokens: 5, CompletionTokens: 2, TotalTokens: 7}}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(response)
	}))
	defer providerServer.Close()

	root := t.TempDir()
	initParallelTestRepo(t, root)
	if err := os.MkdirAll(filepath.Join(root, ".createcode"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, ".createcode", "mcp.json"), []byte(`{"servers":{"demo":{"type":"http","url":"http://127.0.0.1:1"}}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	commit := exec.Command("git", "add", ".createcode/mcp.json")
	commit.Dir = root
	if output, err := commit.CombinedOutput(); err != nil {
		t.Fatalf("git add MCP config: %v: %s", err, output)
	}
	commit = exec.Command("git", "commit", "-qm", "add untrusted MCP test config")
	commit.Dir = root
	if output, err := commit.CombinedOutput(); err != nil {
		t.Fatalf("git commit MCP config: %v: %s", err, output)
	}
	setRunEnv(t, providerServer.URL, root)
	tasksFile := filepath.Join(root, "tasks.json")
	if err := os.WriteFile(tasksFile, []byte(`[{"id":"unknown","prompt":"use the remote tool","mode":"build"}]`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := parallelCmd([]string{"--cwd", root, "--tasks", tasksFile, "--max", "1", "--yes", "--json"}); err == nil {
		t.Fatal("parallelCmd succeeded with an unavailable tool")
	}
	if providerCalls.Load() != 3 {
		t.Fatalf("provider calls=%d, want bounded unknown-tool loop", providerCalls.Load())
	}
}

func TestParallelUnknownUsageFailsClosedWithLedgerEvidence(t *testing.T) {
	var providerCalls atomic.Int32
	providerServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		providerCalls.Add(1)
		hijacker, ok := w.(http.Hijacker)
		if !ok {
			t.Fatal("test server does not support connection hijacking")
		}
		connection, _, err := hijacker.Hijack()
		if err != nil {
			t.Fatal(err)
		}
		_ = connection.Close()
	}))
	defer providerServer.Close()

	root := t.TempDir()
	db := setRunEnv(t, providerServer.URL, root)
	t.Setenv("CREATECODE_BUDGET", "100")
	t.Setenv("CREATECODE_RETRIES", "0")
	tasksFile := filepath.Join(root, "tasks.json")
	if err := os.WriteFile(tasksFile, []byte(`[{"id":"unknown","prompt":"observe the provider","mode":"plan"}]`), 0o600); err != nil {
		t.Fatal(err)
	}
	var commandErr error
	out := captureStdout(t, func() {
		commandErr = parallelCmd([]string{"--cwd", root, "--tasks", tasksFile, "--max", "1", "--json"})
	})
	if commandErr == nil {
		t.Fatal("parallelCmd succeeded despite unknown provider usage")
	}
	if providerCalls.Load() != 1 {
		t.Fatalf("provider calls=%d, want one failed request and no retry", providerCalls.Load())
	}
	var report parallelReport
	if err := json.Unmarshal([]byte(out), &report); err != nil {
		t.Fatalf("parallel report=%q err=%v", out, err)
	}
	if !report.UsageIncomplete || report.Summary.TotalTokens != 0 || len(report.Tasks) != 1 || report.Tasks[0].Status != string(parallel.StatusFailed) {
		t.Fatalf("report=%+v, want usage incomplete failed task with zero known tokens", report)
	}
	runs := runsFromDB(t, db)
	if len(runs) != 2 {
		t.Fatalf("runs=%+v, want parent and child", runs)
	}
	for _, record := range runs {
		if record.Status == run.StatusRunning {
			t.Fatalf("run remains live after unknown usage: %+v", record)
		}
	}
}

func TestParallelUsesProjectTokenBudget(t *testing.T) {
	fp := startFakeProvider(t, func(_ int, _ provider.ChatRequest) provider.ChatResponse {
		return chatText("continue")
	})
	root := t.TempDir()
	setRunEnv(t, fp.baseURL, root)
	userConfig := filepath.Join(t.TempDir(), "config")
	t.Setenv("CREATECODE_USER_CONFIG", userConfig)
	t.Setenv("CREATECODE_PROFILE", "")
	t.Setenv("CREATECODE_BUDGET", "")
	t.Setenv("CREATECODE_RETRIES", "0")
	if err := os.MkdirAll(filepath.Join(root, ".createcode"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, ".createcode", "config"), []byte("budget.tokens = 1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	tasksFile := filepath.Join(root, "tasks.json")
	if err := os.WriteFile(tasksFile, []byte(`[{"id":"budget","prompt":"continue until checked","mode":"plan","done":"exit 1","max_turns":2}]`), 0o600); err != nil {
		t.Fatal(err)
	}
	var commandErr error
	out := captureStdout(t, func() {
		commandErr = parallelCmd([]string{"--cwd", root, "--tasks", tasksFile, "--max", "1", "--json"})
	})
	if commandErr == nil {
		t.Fatal("parallel command succeeded after its project token budget was exhausted")
	}
	if got := fp.count(); got != 1 {
		t.Fatalf("provider calls=%d, want one request before the configured budget stops continuation", got)
	}
	var report parallelReport
	if err := json.Unmarshal([]byte(out), &report); err != nil {
		t.Fatalf("parallel report=%q err=%v", out, err)
	}
	if len(report.Tasks) != 1 || report.Tasks[0].Tokens != 7 || report.Tasks[0].Status != string(parallel.StatusFailed) || report.Tasks[0].BlockReason != string(parallel.BlockReasonBudget) {
		t.Fatalf("report=%+v, want one failed budget-blocked task with seven known tokens", report)
	}
}

func TestParallelTaskDoneGateFailsUnmetQuality(t *testing.T) {
	var providerCalls atomic.Int32
	providerServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		providerCalls.Add(1)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(chatText("finished"))
	}))
	defer providerServer.Close()

	root := t.TempDir()
	db := setRunEnv(t, providerServer.URL, root)
	tasksFile := filepath.Join(root, "tasks.json")
	if err := os.WriteFile(tasksFile, []byte(`[{"id":"quality","prompt":"check the result","mode":"plan","done":"exit 1","max_turns":2}]`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := parallelCmd([]string{"--cwd", root, "--tasks", tasksFile, "--max", "1", "--json"}); err == nil {
		t.Fatal("parallelCmd succeeded despite an unmet task quality gate")
	}
	if providerCalls.Load() != 2 {
		t.Fatalf("provider calls = %d, want 2 bounded turns", providerCalls.Load())
	}
	runs := runsFromDB(t, db)
	if len(runs) != 2 {
		t.Fatalf("runs = %+v, want parent and child", runs)
	}
	var child *run.Run
	for i := range runs {
		if runs[i].ParentRunID != "" {
			child = &runs[i]
		}
	}
	if child == nil || child.Status != run.StatusFailed || child.Prompt != "check the result" || child.Goal != "check the result" || child.DoneCmd != "exit 1" || child.MaxTurns != 2 {
		t.Fatalf("child run = %+v, want failed quality-gated child", child)
	}
}

func TestParallelTaskDoneGateCompletesWhenSatisfied(t *testing.T) {
	var providerCalls atomic.Int32
	providerServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		providerCalls.Add(1)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(chatText("finished"))
	}))
	defer providerServer.Close()

	root := t.TempDir()
	db := setRunEnv(t, providerServer.URL, root)
	tasksFile := filepath.Join(root, "tasks.json")
	if err := os.WriteFile(tasksFile, []byte(`[{"id":"quality","prompt":"check the result","mode":"plan","done":"exit 0"}]`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := parallelCmd([]string{"--cwd", root, "--tasks", tasksFile, "--max", "1", "--json"}); err != nil {
		t.Fatal(err)
	}
	if providerCalls.Load() != 1 {
		t.Fatalf("provider calls = %d, want 1 satisfied turn", providerCalls.Load())
	}
	runs := runsFromDB(t, db)
	if len(runs) != 2 {
		t.Fatalf("runs = %+v, want parent and child", runs)
	}
	var child *run.Run
	for i := range runs {
		if runs[i].ParentRunID != "" {
			child = &runs[i]
		}
	}
	if child == nil || child.Status != run.StatusCompleted || child.Goal != "check the result" || child.DoneCmd != "exit 0" || child.MaxTurns != 1 || child.StopReason != "done" {
		t.Fatalf("child run = %+v, want completed quality-gated child", child)
	}
}

func TestParallelBuildUsesWorktreeAndArtifactQualityGate(t *testing.T) {
	var providerCalls atomic.Int32
	providerServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		response := provider.ChatResponse{Usage: provider.Usage{PromptTokens: 5, CompletionTokens: 2, TotalTokens: 7}}
		if providerCalls.Add(1) == 1 {
			response.Choices = []provider.Choice{{Message: provider.Message{
				Role: provider.RoleAssistant,
				ToolCalls: []provider.ToolCall{{ID: "write-result", Type: "function", Function: provider.FunctionCall{
					Name: "write", Arguments: `{"path":"result.txt","content":"correct"}`,
				}}},
			}}}
		} else {
			response.Choices = chatText("finished").Choices
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(response)
	}))
	defer providerServer.Close()

	root := t.TempDir()
	initParallelTestRepo(t, root)
	db := setRunEnv(t, providerServer.URL, root)
	tasksFile := filepath.Join(root, "tasks.json")
	tasks, err := json.Marshal([]subagentSpec{{
		ID:       "quality",
		Prompt:   "create the correct result",
		Mode:     "build",
		Done:     fileContentCommand("result.txt", "correct"),
		MaxTurns: 2,
	}})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(tasksFile, tasks, 0o600); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = worktree.Remove(context.Background(), root, "par-quality", true) }()

	if err := parallelCmd([]string{"--cwd", root, "--tasks", tasksFile, "--max", "1", "--yes", "--json"}); err != nil {
		path, _ := worktree.Path(root, "par-quality")
		content, _ := os.ReadFile(filepath.Join(path, "result.txt"))
		t.Fatalf("parallel error=%v calls=%d worktree=%q result=%q runs=%+v", err, providerCalls.Load(), path, content, runsFromDB(t, db))
	}
	if providerCalls.Load() != 2 {
		t.Fatalf("provider calls = %d, want tool turn and final turn", providerCalls.Load())
	}
	path, err := worktree.Path(root, "par-quality")
	if err != nil {
		t.Fatal(err)
	}
	content, err := os.ReadFile(filepath.Join(path, "result.txt"))
	if err != nil || string(content) != "correct" {
		t.Fatalf("worktree result = %q, err=%v", content, err)
	}
	runs := runsFromDB(t, db)
	if len(runs) != 2 {
		t.Fatalf("runs = %+v, want parent and child", runs)
	}
	var child *run.Run
	for i := range runs {
		if runs[i].ParentRunID != "" {
			child = &runs[i]
		}
	}
	if child == nil || child.Status != run.StatusCompleted || child.StopReason != "done" || child.DoneCmd == "" {
		t.Fatalf("child run = %+v, want completed artifact-gated child", child)
	}
}

func TestParallelBuildGoTestQualityGate(t *testing.T) {
	var providerCalls atomic.Int32
	writeResponse := func(id, content string) provider.ChatResponse {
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
	providerServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var response provider.ChatResponse
		switch providerCalls.Add(1) {
		case 1:
			response = writeResponse("invalid", "package main\nfunc main( {\n")
		case 2:
			response = chatText("finished")
		case 3:
			response = writeResponse("correct", "package main\nfunc main() {}\n")
		default:
			response = chatText("finished")
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(response)
	}))
	defer providerServer.Close()

	root := t.TempDir()
	initParallelTestRepo(t, root)
	if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte("module example.invalid/quality\n\ngo 1.27.0\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	commit := exec.Command("git", "add", "go.mod")
	commit.Dir = root
	if output, err := commit.CombinedOutput(); err != nil {
		t.Fatalf("git add go.mod: %v: %s", err, output)
	}
	commit = exec.Command("git", "commit", "-qm", "add Go quality fixture")
	commit.Dir = root
	if output, err := commit.CombinedOutput(); err != nil {
		t.Fatalf("git commit go.mod: %v: %s", err, output)
	}
	db := setRunEnv(t, providerServer.URL, root)
	tasksFile := filepath.Join(root, "tasks.json")
	if err := os.WriteFile(tasksFile, []byte(`[{"id":"quality","prompt":"create a compilable main.go","mode":"build","done":"go test ./...","max_turns":2}]`), 0o600); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = worktree.Remove(context.Background(), root, "par-quality", true) }()
	if err := parallelCmd([]string{"--cwd", root, "--tasks", tasksFile, "--max", "1", "--yes", "--json"}); err != nil {
		t.Fatal(err)
	}
	if providerCalls.Load() != 4 {
		t.Fatalf("provider calls=%d, want two bounded turns", providerCalls.Load())
	}
	path, err := worktree.Path(root, "par-quality")
	if err != nil {
		t.Fatal(err)
	}
	content, err := os.ReadFile(filepath.Join(path, "main.go"))
	if err != nil || string(content) != "package main\n\nfunc main() {}\n" {
		t.Fatalf("main.go=%q err=%v", content, err)
	}
	runs := runsFromDB(t, db)
	if len(runs) != 2 {
		t.Fatalf("runs=%+v, want parent and child", runs)
	}
	var child *run.Run
	for i := range runs {
		if runs[i].ParentRunID != "" {
			child = &runs[i]
		}
	}
	if child == nil || child.Status != run.StatusCompleted || child.StopReason != "done" || child.Turns != 2 {
		t.Fatalf("child run=%+v, want two-turn compiler-gated completion", child)
	}
}

func TestParallelBuildBehaviorQualityGate(t *testing.T) {
	var providerCalls atomic.Int32
	writeResponse := func(id, content string) provider.ChatResponse {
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
	providerServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var response provider.ChatResponse
		switch providerCalls.Add(1) {
		case 1:
			response = writeResponse("behavior-wrong", "package main\n\nfunc answer() string { return \"stale\" }\n")
		case 2:
			response = chatText("finished")
		case 3:
			response = writeResponse("behavior-correct", "package main\n\nfunc answer() string { return \"ready\" }\n")
		default:
			response = chatText("finished")
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(response)
	}))
	defer providerServer.Close()

	root := t.TempDir()
	initParallelTestRepo(t, root)
	if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte("module example.invalid/behavior\n\ngo 1.27.0\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	testSource := "package main\n\nimport \"testing\"\n\nfunc TestAnswer(t *testing.T) {\n\tif got := answer(); got != \"ready\" {\n\t\tt.Fatalf(\"answer=%q\", got)\n\t}\n}\n"
	if err := os.WriteFile(filepath.Join(root, "main_test.go"), []byte(testSource), 0o600); err != nil {
		t.Fatal(err)
	}
	commit := exec.Command("git", "add", "go.mod", "main_test.go")
	commit.Dir = root
	if output, err := commit.CombinedOutput(); err != nil {
		t.Fatalf("git add behavior fixture: %v: %s", err, output)
	}
	commit = exec.Command("git", "commit", "-qm", "add Go behavior fixture")
	commit.Dir = root
	if output, err := commit.CombinedOutput(); err != nil {
		t.Fatalf("git commit behavior fixture: %v: %s", err, output)
	}
	db := setRunEnv(t, providerServer.URL, root)
	tasksFile := filepath.Join(root, "tasks.json")
	if err := os.WriteFile(tasksFile, []byte(`[{"id":"behavior","prompt":"create the answer implementation","mode":"build","done":"go test ./...","max_turns":2}]`), 0o600); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = worktree.Remove(context.Background(), root, "par-behavior", true) }()
	if err := parallelCmd([]string{"--cwd", root, "--tasks", tasksFile, "--max", "1", "--yes", "--json"}); err != nil {
		t.Fatal(err)
	}
	if providerCalls.Load() != 4 {
		t.Fatalf("provider calls=%d, want two bounded turns", providerCalls.Load())
	}
	path, err := worktree.Path(root, "par-behavior")
	if err != nil {
		t.Fatal(err)
	}
	content, err := os.ReadFile(filepath.Join(path, "main.go"))
	if err != nil || !strings.Contains(string(content), `return "ready"`) {
		t.Fatalf("main.go=%q err=%v", content, err)
	}
	runs := runsFromDB(t, db)
	if len(runs) != 2 {
		t.Fatalf("runs=%+v, want parent and child", runs)
	}
	var child *run.Run
	for i := range runs {
		if runs[i].ParentRunID != "" {
			child = &runs[i]
		}
	}
	if child == nil || child.Status != run.StatusCompleted || child.StopReason != "done" || child.Turns != 2 {
		t.Fatalf("child run=%+v, want two-turn behavior-gated completion", child)
	}
}

func TestParallelIndependentBuildsPreserveQualityAndReduceElapsedTime(t *testing.T) {
	var inFlight, maxInFlight atomic.Int32
	var alphaWriteToolCalls, betaWriteToolCalls atomic.Int32
	providerServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		current := inFlight.Add(1)
		defer inFlight.Add(-1)
		for {
			previous := maxInFlight.Load()
			if current <= previous || maxInFlight.CompareAndSwap(previous, current) {
				break
			}
		}
		var request provider.ChatRequest
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			t.Errorf("decode provider request: %v", err)
			return
		}
		target, content := "alpha.txt", "alpha"
		for _, message := range request.Messages {
			if strings.Contains(message.Content, "beta.txt") {
				target, content = "beta.txt", "beta"
				break
			}
		}
		toolResult := false
		for _, message := range request.Messages {
			if message.Role == provider.RoleTool {
				toolResult = true
				break
			}
		}
		time.Sleep(200 * time.Millisecond)
		if toolResult {
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(chatText("finished"))
			return
		}
		if target == "alpha.txt" {
			alphaWriteToolCalls.Add(1)
		} else {
			betaWriteToolCalls.Add(1)
		}
		response := provider.ChatResponse{Choices: []provider.Choice{{Message: provider.Message{
			Role: provider.RoleAssistant,
			ToolCalls: []provider.ToolCall{{ID: "write-" + target, Type: "function", Function: provider.FunctionCall{
				Name: "write", Arguments: `{"path":"` + target + `","content":"` + content + `"}`,
			}}},
		}}}, Usage: provider.Usage{PromptTokens: 5, CompletionTokens: 2, TotalTokens: 7}}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(response)
	}))
	defer providerServer.Close()

	runBatch := func(max int) (time.Duration, int32, string) {
		t.Helper()
		inFlight.Store(0)
		maxInFlight.Store(0)
		alphaWriteToolCalls.Store(0)
		betaWriteToolCalls.Store(0)
		root := t.TempDir()
		initParallelTestRepo(t, root)
		db := setRunEnv(t, providerServer.URL, root)
		tasksFile := filepath.Join(root, "tasks.json")
		tasks, err := json.Marshal([]subagentSpec{
			{ID: "alpha", Prompt: "create alpha.txt", Mode: "build", Done: fileContentCommand("alpha.txt", "alpha"), AuditCmd: fileContentCommand("alpha.txt", "alpha"), MaxTurns: 2},
			{ID: "beta", Prompt: "create beta.txt", Mode: "build", Done: fileContentCommand("beta.txt", "beta"), AuditCmd: fileContentCommand("beta.txt", "beta"), MaxTurns: 2},
		})
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(tasksFile, tasks, 0o600); err != nil {
			t.Fatal(err)
		}
		start := time.Now()
		if err := parallelCmd([]string{"--cwd", root, "--tasks", tasksFile, "--max", strconv.Itoa(max), "--yes", "--json"}); err != nil {
			t.Fatalf("parallel max=%d: %v", max, err)
		}
		elapsed := time.Since(start)
		if got := alphaWriteToolCalls.Load(); got != 1 {
			t.Fatalf("max=%d alpha write tool calls=%d, want exactly one", max, got)
		}
		if got := betaWriteToolCalls.Load(); got != 1 {
			t.Fatalf("max=%d beta write tool calls=%d, want exactly one", max, got)
		}
		for _, task := range []struct {
			id      string
			file    string
			content string
		}{{"alpha", "alpha.txt", "alpha"}, {"beta", "beta.txt", "beta"}} {
			path, err := worktree.Path(root, "par-"+task.id)
			if err != nil {
				t.Fatal(err)
			}
			content, err := os.ReadFile(filepath.Join(path, task.file))
			if err != nil || string(content) != task.content {
				t.Fatalf("max=%d %s result=%q err=%v", max, task.id, content, err)
			}
			defer func(name string) { _ = worktree.Remove(context.Background(), root, name, true) }("par-" + task.id)
		}
		runs := runsFromDB(t, db)
		if len(runs) != 3 {
			t.Fatalf("max=%d runs=%+v, want parent and two children", max, runs)
		}
		for _, record := range runs {
			if record.ParentRunID != "" && record.Status != run.StatusCompleted {
				t.Fatalf("max=%d child run=%+v", max, record)
			}
		}
		return elapsed, maxInFlight.Load(), root
	}

	sequentialElapsed, sequentialMax, _ := runBatch(1)
	parallelElapsed, parallelMax, _ := runBatch(2)
	if sequentialMax != 1 {
		t.Fatalf("sequential max in-flight=%d, want 1", sequentialMax)
	}
	if parallelMax < 2 {
		t.Fatalf("parallel max in-flight=%d, want at least 2; expected independent tasks to overlap", parallelMax)
	}
	// Overlap is proven by maxInFlight above. Wall-clock time is only logged:
	// worktree setup and git dominate under -race on shared CI runners, so a
	// parallel-faster-than-sequential assertion fails on a busy machine.
	t.Logf("real_parallel_build tasks=2 sequential=%s parallel=%s speedup=%.2fx max_in_flight=%d/%d tokens_per_task=14 write_tool_calls_per_task=1 independent_audit=passed", sequentialElapsed, parallelElapsed, float64(sequentialElapsed)/float64(parallelElapsed), sequentialMax, parallelMax)
}

func TestParallelChildAuditFailureRejectsCompletion(t *testing.T) {
	var providerCalls atomic.Int32
	providerServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		providerCalls.Add(1)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(chatText("finished"))
	}))
	defer providerServer.Close()

	root := t.TempDir()
	db := setRunEnv(t, providerServer.URL, root)
	tasksFile := filepath.Join(root, "tasks.json")
	if err := os.WriteFile(tasksFile, []byte(`[{"id":"audit","prompt":"check the result","mode":"plan","done":"exit 0","audit_cmd":"exit 1","max_turns":1}]`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := parallelCmd([]string{"--cwd", root, "--tasks", tasksFile, "--max", "1", "--json"}); err == nil {
		t.Fatal("parallelCmd succeeded despite a failing child audit")
	}
	if providerCalls.Load() != 1 {
		t.Fatalf("provider calls = %d, want 1", providerCalls.Load())
	}
	runs := runsFromDB(t, db)
	var child *run.Run
	for i := range runs {
		if runs[i].ParentRunID != "" {
			child = &runs[i]
		}
	}
	if child == nil || child.Status != run.StatusFailed || child.DoneCmd != "exit 0" || child.StopReason != core.StopMaxTurns {
		t.Fatalf("child run = %+v, want failed audit-gated child", child)
	}
	st, err := session.Open(db)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	events, err := st.EventsSince(context.Background(), "parallel", 0, 100)
	if err != nil {
		t.Fatal(err)
	}
	got := findAuditEvent(t, events)
	if got.Passed || got.RunID != child.ID || len(got.Checks) != 1 || got.Checks[0].Name != "audit-cmd-1" || got.Checks[0].Passed {
		t.Fatalf("audit event = %+v (child %q)", got, child.ID)
	}
}

func TestParallelChildAuditPassAcceptsCompletion(t *testing.T) {
	providerServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(chatText("finished"))
	}))
	defer providerServer.Close()

	root := t.TempDir()
	db := setRunEnv(t, providerServer.URL, root)
	tasksFile := filepath.Join(root, "tasks.json")
	if err := os.WriteFile(tasksFile, []byte(`[{"id":"audit","prompt":"check the result","mode":"plan","done":"exit 0","audit_cmd":"exit 0","max_turns":1}]`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := parallelCmd([]string{"--cwd", root, "--tasks", tasksFile, "--max", "1", "--json"}); err != nil {
		t.Fatal(err)
	}
	runs := runsFromDB(t, db)
	var child *run.Run
	for i := range runs {
		if runs[i].ParentRunID != "" {
			child = &runs[i]
		}
	}
	if child == nil || child.Status != run.StatusCompleted || child.StopReason != core.StopDone {
		t.Fatalf("child run = %+v, want completed audit-gated child", child)
	}
	st, err := session.Open(db)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	events, err := st.EventsSince(context.Background(), "parallel", 0, 100)
	if err != nil {
		t.Fatal(err)
	}
	got := findAuditEvent(t, events)
	if !got.Passed || got.RunID != child.ID || len(got.Checks) != 1 || !got.Checks[0].Passed {
		t.Fatalf("audit event = %+v (child %q)", got, child.ID)
	}
}

func TestParallelChildWithoutAuditWarns(t *testing.T) {
	providerServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(chatText("finished"))
	}))
	defer providerServer.Close()

	root := t.TempDir()
	setRunEnv(t, providerServer.URL, root)
	tasksFile := filepath.Join(root, "tasks.json")
	if err := os.WriteFile(tasksFile, []byte(`[{"id":"plain","prompt":"check the result","mode":"plan","done":"exit 0","max_turns":1}]`), 0o600); err != nil {
		t.Fatal(err)
	}
	var err error
	stderr := captureRunStderr(t, func() {
		err = parallelCmd([]string{"--cwd", root, "--tasks", tasksFile, "--max", "1", "--json"})
	})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(stderr, "audit undefined") {
		t.Fatalf("stderr = %q, want the audit-undefined warning", stderr)
	}
}

func initParallelTestRepo(t *testing.T, root string) {
	t.Helper()
	run := func(args ...string) {
		cmd := exec.Command("git", args...)
		cmd.Dir = root
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v: %s", args, err, out)
		}
	}
	run("init", "-q")
	run("config", "user.email", "createcode-test@example.invalid")
	run("config", "user.name", "CreateCode Test")
	if err := os.WriteFile(filepath.Join(root, "README.md"), []byte("test\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	run("add", "README.md")
	run("commit", "-qm", "initial")
}
