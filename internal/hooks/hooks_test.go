package hooks

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/nemuio-o/createcode/internal/workspacetrust"
)

func TestLoadMissingIsNotConfigured(t *testing.T) {
	if Load(t.TempDir()).Configured() {
		t.Fatal("expected hooks to be unconfigured without a file")
	}
}

func TestPreToolFailureBlocks(t *testing.T) {
	root := t.TempDir()
	workspacetrust.TrustForTest(t, root)
	if err := os.MkdirAll(filepath.Join(root, ".createcode"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, ".createcode", "hooks.json"), []byte(`{"pre_tool":["exit 3"]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	h := Load(root)
	if !h.Configured() {
		t.Fatal("expected configured")
	}
	if err := h.PreTool(context.Background(), "write", nil); err == nil {
		t.Fatal("expected a failing pre_tool hook to block")
	}
}

func TestPostToolNeverFails(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, ".createcode"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, ".createcode", "hooks.json"), []byte(`{"post_tool":["exit 4"]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	Load(root).PostTool(context.Background(), "write", "out", false) // must not panic
}

func TestClaudeHookStdinPayloads(t *testing.T) {
	requireWindows(t)
	project, plugins := newClaudeRoots(t)
	writeClaudePlugin(t, plugins, "io", map[string][]claudeGroup{
		"PreToolUse":  {{Matcher: "*", Hooks: []claudeHook{commandHook("more > pre.json", 0)}}},
		"PostToolUse": {{Matcher: "*", Hooks: []claudeHook{commandHook("more > post.json", 0)}}},
		"PreCompact":  {{Matcher: "*", Hooks: []claudeHook{commandHook("more > compact.json", 0)}}},
	})
	trustClaudePlugins(t, project, "io")

	h := Load(project)
	if events := h.Events(); len(events) != 0 {
		t.Fatalf("PreCompact should be supported, unsupported = %v", events)
	}
	if err := h.PreTool(context.Background(), "bash", []byte(`{"command":"x"}`)); err != nil {
		t.Fatal(err)
	}
	h.PostTool(context.Background(), "bash", "tool-result", true)
	h.PreCompact(context.Background(), "auto")

	read := func(name string) string {
		t.Helper()
		data, err := os.ReadFile(filepath.Join(project, name))
		if err != nil {
			t.Fatalf("read %s: %v", name, err)
		}
		return string(data)
	}
	pre := read("pre.json")
	for _, want := range []string{`"hook_event_name":"PreToolUse"`, `"tool_name":"bash"`, `"command":"x"`} {
		if !strings.Contains(pre, want) {
			t.Fatalf("pre payload = %s (missing %s)", pre, want)
		}
	}
	post := read("post.json")
	for _, want := range []string{`"hook_event_name":"PostToolUse"`, `"tool_output":"tool-result"`, `"is_error":true`} {
		if !strings.Contains(post, want) {
			t.Fatalf("post payload = %s (missing %s)", post, want)
		}
	}
	compact := read("compact.json")
	for _, want := range []string{`"hook_event_name":"PreCompact"`, `"trigger":"auto"`} {
		if !strings.Contains(compact, want) {
			t.Fatalf("compact payload = %s (missing %s)", compact, want)
		}
	}
}

func TestConfigPreCompactRuns(t *testing.T) {
	requireWindows(t)
	root := t.TempDir()
	workspacetrust.TrustForTest(t, root)
	if err := os.MkdirAll(filepath.Join(root, ".createcode"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, ".createcode", "hooks.json"), []byte(`{"pre_compact":["more > compact.json"]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	h := Load(root)
	if !h.Configured() {
		t.Fatal("pre_compact must make the runner configured")
	}
	h.PreCompact(context.Background(), "manual")
	data, err := os.ReadFile(filepath.Join(root, "compact.json"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), `"trigger":"manual"`) {
		t.Fatalf("payload = %s", data)
	}
}

func TestOnCompleteRunsWithRunEnv(t *testing.T) {
	root := t.TempDir()
	workspacetrust.TrustForTest(t, root)
	if err := os.MkdirAll(filepath.Join(root, ".createcode"), 0o755); err != nil {
		t.Fatal(err)
	}
	command := `printf '%s %s %s' "$CREATECODE_RUN_ID" "$CREATECODE_SESSION_ID" "$CREATECODE_RUN_STATUS" > completed.txt`
	if runtime.GOOS == "windows" {
		command = `echo %CREATECODE_RUN_ID% %CREATECODE_SESSION_ID% %CREATECODE_RUN_STATUS% > completed.txt`
	}
	payload, err := json.Marshal(map[string][]string{"on_complete": {command}})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, ".createcode", "hooks.json"), payload, 0o644); err != nil {
		t.Fatal(err)
	}
	h := Load(root)
	if !h.Configured() {
		t.Fatal("on_complete must make the runner configured")
	}
	h.OnComplete(context.Background(), "run-1", "ses-1", "cancelled")
	data, err := os.ReadFile(filepath.Join(root, "completed.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "run-1 ses-1 cancelled") {
		t.Fatalf("hook env = %q, want the run id, session id and status", data)
	}
}

func TestOnCompleteFailureIsIgnored(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, ".createcode"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, ".createcode", "hooks.json"), []byte(`{"on_complete":["exit 4"]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	Load(root).OnComplete(context.Background(), "run-1", "ses-1", "failed") // must not panic or block the caller
}
