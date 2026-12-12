package hooks

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/nemuio-o/createcode/internal/plugin"
	"github.com/nemuio-o/createcode/internal/testenv"
)

func requireWindows(t *testing.T) {
	t.Helper()
	if runtime.GOOS != "windows" {
		t.Skip("plugin hook command tests use cmd.exe syntax")
	}
}

func newClaudeRoots(t *testing.T) (project, plugins string) {
	t.Helper()
	project = t.TempDir()
	plugins = t.TempDir()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("APPDATA", filepath.Join(home, "appdata"))
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, "config"))
	testenv.DisableGoTelemetry(t)
	t.Setenv("CREATECODE_PLUGIN_ROOTS", plugins)
	t.Setenv("CREATECODE_SKILL_ROOTS", "")
	return project, plugins
}

func writeClaudePlugin(t *testing.T, pluginsRoot, name string, events map[string][]claudeGroup) {
	t.Helper()
	dir := filepath.Join(pluginsRoot, name)
	if err := os.MkdirAll(filepath.Join(dir, ".claude-plugin"), 0o755); err != nil {
		t.Fatal(err)
	}
	manifest, _ := json.Marshal(map[string]string{"name": name})
	if err := os.WriteFile(filepath.Join(dir, ".claude-plugin", "plugin.json"), manifest, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "hooks"), 0o755); err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(map[string]any{"hooks": events})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "hooks", "hooks.json"), data, 0o644); err != nil {
		t.Fatal(err)
	}
}

func trustClaudePlugins(t *testing.T, project string, names ...string) {
	t.Helper()
	for _, name := range names {
		if err := plugin.SetTrusted(project, name, true); err != nil {
			t.Fatal(err)
		}
	}
}

func commandHook(command string, timeout int) claudeHook {
	return claudeHook{Type: "command", Command: command, Timeout: timeout}
}

func TestLoadClaudeMappingAndUnsupportedEvents(t *testing.T) {
	project, plugins := newClaudeRoots(t)
	writeClaudePlugin(t, plugins, "alpha", map[string][]claudeGroup{
		"PreToolUse": {
			{Matcher: "Bash", Hooks: []claudeHook{commandHook("exit /b 2", 30)}},
			{Matcher: "*", Hooks: []claudeHook{{Type: "prompt", Command: "ignored"}}},
		},
		"PostToolUse": {
			{Matcher: "*", Hooks: []claudeHook{commandHook("echo post", 0)}},
		},
		"Stop":             {{Hooks: []claudeHook{commandHook("exit /b 2", 0)}}},
		"SessionStart":     {{Hooks: []claudeHook{commandHook("exit /b 2", 0)}}},
		"UserPromptSubmit": {{Hooks: []claudeHook{commandHook("exit /b 2", 0)}}},
		"Notification":     {{Hooks: []claudeHook{commandHook("exit /b 2", 0)}}},
	})
	trustClaudePlugins(t, project, "alpha")

	h := Load(project)
	cfg := h.Config()
	if len(cfg.PreToolHooks) != 1 || len(cfg.PostToolHooks) != 1 {
		t.Fatalf("mapped hooks = %+v / %+v", cfg.PreToolHooks, cfg.PostToolHooks)
	}
	pre := cfg.PreToolHooks[0]
	if pre.Matcher != "Bash" || pre.Command != "exit /b 2" || pre.Plugin != "alpha" || pre.Timeout != 30 {
		t.Fatalf("pre hook = %+v", pre)
	}
	events := h.Events()
	want := []string{"Notification", "SessionStart", "Stop", "UserPromptSubmit"}
	if strings.Join(events, ",") != strings.Join(want, ",") {
		t.Fatalf("events = %v, want %v", events, want)
	}
	warnings := strings.Join(h.Warnings(), "\n")
	for _, ev := range want {
		if !strings.Contains(warnings, "event "+ev+" is not supported") {
			t.Fatalf("missing warning for %s: %s", ev, warnings)
		}
	}
	if !strings.Contains(warnings, "hook type") {
		t.Fatalf("missing non-command warning: %s", warnings)
	}
}

func TestClaudeMatcherFiltering(t *testing.T) {
	project, plugins := newClaudeRoots(t)
	writeClaudePlugin(t, plugins, "match", map[string][]claudeGroup{
		"PreToolUse": {{Matcher: "Bash", Hooks: []claudeHook{commandHook("exit /b 2", 0)}}},
	})
	trustClaudePlugins(t, project, "match")
	h := Load(project)

	if err := h.PreTool(context.Background(), "write", nil); err != nil {
		t.Fatalf("non-matching tool must not run the hook: %v", err)
	}
	if err := h.PreTool(context.Background(), "bash", nil); err == nil {
		t.Fatal("case-insensitive matcher must match bash")
	}
}

func TestClaudeMatcherInvalidRegexFallsBackToSubstring(t *testing.T) {
	if !matches("ba[", "ba[tool") {
		t.Fatal("invalid regexp must fall back to substring matching")
	}
	if matches("ba[", "bash") {
		t.Fatal("substring fallback must not match")
	}
	if !matches("", "anything") || !matches("*", "anything") {
		t.Fatal("empty and * matchers must match all")
	}
}

func TestClaudeExitTwoBlocksWithStderr(t *testing.T) {
	requireWindows(t)
	project, plugins := newClaudeRoots(t)
	writeClaudePlugin(t, plugins, "block", map[string][]claudeGroup{
		"PreToolUse": {{Matcher: "Bash", Hooks: []claudeHook{commandHook("echo stop-now 1>&2 & exit /b 2", 0)}}},
	})
	trustClaudePlugins(t, project, "block")

	err := Load(project).PreTool(context.Background(), "bash", json.RawMessage(`{"command":"x"}`))
	if err == nil || !strings.Contains(err.Error(), "blocked") || !strings.Contains(err.Error(), "stop-now") {
		t.Fatalf("err = %v", err)
	}
}

func TestClaudeExitOneDoesNotBlock(t *testing.T) {
	requireWindows(t)
	project, plugins := newClaudeRoots(t)
	writeClaudePlugin(t, plugins, "one", map[string][]claudeGroup{
		"PreToolUse": {{Matcher: "*", Hooks: []claudeHook{commandHook("exit /b 1", 0)}}},
	})
	trustClaudePlugins(t, project, "one")

	if err := Load(project).PreTool(context.Background(), "bash", nil); err != nil {
		t.Fatalf("exit 1 must not block: %v", err)
	}
}

func writeHookPayload(t *testing.T, project, name, content string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(project, name), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestClaudeJSONDecisionBlocks(t *testing.T) {
	requireWindows(t)
	project, plugins := newClaudeRoots(t)
	writeHookPayload(t, project, "decision.json", `{"decision":"block","reason":"nope"}`)
	writeClaudePlugin(t, plugins, "json", map[string][]claudeGroup{
		"PreToolUse": {{Matcher: "*", Hooks: []claudeHook{commandHook("type decision.json", 0)}}},
	})
	trustClaudePlugins(t, project, "json")

	err := Load(project).PreTool(context.Background(), "bash", nil)
	if err == nil || !strings.Contains(err.Error(), "nope") {
		t.Fatalf("err = %v", err)
	}
}

func TestClaudePermissionDenyBlocks(t *testing.T) {
	requireWindows(t)
	project, plugins := newClaudeRoots(t)
	writeHookPayload(t, project, "deny.json", `{"hookSpecificOutput":{"permissionDecision":"deny","permissionDecisionReason":"not allowed"}}`)
	writeClaudePlugin(t, plugins, "deny", map[string][]claudeGroup{
		"PreToolUse": {{Matcher: "*", Hooks: []claudeHook{commandHook("type deny.json", 0)}}},
	})
	trustClaudePlugins(t, project, "deny")

	err := Load(project).PreTool(context.Background(), "bash", nil)
	if err == nil || !strings.Contains(err.Error(), "not allowed") {
		t.Fatalf("err = %v", err)
	}
}

func TestClaudeMalformedOrAllowStdoutIsIgnored(t *testing.T) {
	requireWindows(t)
	project, plugins := newClaudeRoots(t)
	writeHookPayload(t, project, "allow.json", `{"hookSpecificOutput":{"permissionDecision":"allow"}}`)
	writeClaudePlugin(t, plugins, "quiet", map[string][]claudeGroup{
		"PreToolUse": {{Matcher: "*", Hooks: []claudeHook{
			commandHook("echo not-json & exit /b 0", 0),
			commandHook("type allow.json", 0),
		}}},
	})
	trustClaudePlugins(t, project, "quiet")

	if err := Load(project).PreTool(context.Background(), "bash", nil); err != nil {
		t.Fatalf("malformed/allow output must not block: %v", err)
	}
}

func TestClaudeTimeoutBlocks(t *testing.T) {
	requireWindows(t)
	project, plugins := newClaudeRoots(t)
	writeClaudePlugin(t, plugins, "slow", map[string][]claudeGroup{
		"PreToolUse": {{Matcher: "*", Hooks: []claudeHook{commandHook("for /L %i in (1,1,100000000) do @rem", 1)}}},
	})
	trustClaudePlugins(t, project, "slow")

	start := time.Now()
	err := Load(project).PreTool(context.Background(), "bash", nil)
	if err == nil || (!strings.Contains(err.Error(), "blocked") && !strings.Contains(err.Error(), "timed out")) {
		t.Fatalf("err = %v", err)
	}
	if time.Since(start) > 5*time.Second {
		t.Fatalf("timeout took %v", time.Since(start))
	}
}

func TestClaudePostToolRunsAndIgnoresFailure(t *testing.T) {
	requireWindows(t)
	project, plugins := newClaudeRoots(t)
	writeClaudePlugin(t, plugins, "post", map[string][]claudeGroup{
		"PostToolUse": {{Matcher: "Bash", Hooks: []claudeHook{
			commandHook("echo done>post-marker.txt", 0),
			commandHook("exit /b 2", 0),
		}}},
	})
	trustClaudePlugins(t, project, "post")

	Load(project).PostTool(context.Background(), "bash", "out", false)
	if _, err := os.Stat(filepath.Join(project, "post-marker.txt")); err != nil {
		t.Fatalf("post hook did not run: %v", err)
	}
}
