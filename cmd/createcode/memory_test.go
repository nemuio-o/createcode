package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nemuio-o/createcode/internal/tool"
)

func TestMemoryCmd(t *testing.T) {
	dir := t.TempDir()
	if err := memoryCmd([]string{"add", "remember", "this", "--cwd", dir}); err != nil {
		t.Fatalf("memory add: %v", err)
	}
	out := captureStdout(t, func() {
		if err := memoryCmd([]string{"show", "--cwd", dir}); err != nil {
			t.Fatalf("memory show: %v", err)
		}
	})
	if !strings.Contains(out, "remember this") {
		t.Fatalf("out = %q", out)
	}
	p := captureStdout(t, func() {
		if err := memoryCmd([]string{"path", "--cwd", dir}); err != nil {
			t.Fatalf("memory path: %v", err)
		}
	})
	if !strings.Contains(p, "memory.md") {
		t.Fatalf("path = %q", p)
	}
	if err := memoryCmd([]string{"add", "--cwd", dir}); err == nil {
		t.Fatal("empty add = nil error")
	}
	if err := memoryCmd([]string{"--nope"}); err == nil {
		t.Fatal("unknown flag = nil error")
	}
	if err := memoryCmd([]string{"show", "--cwd="}); err == nil {
		t.Fatal("empty --cwd = nil error")
	}
	if err := memoryCmd([]string{"add", "--bogus", "text", "--cwd", dir}); err == nil {
		t.Fatal("unknown flag in add = nil error")
	}
}

func TestProjectRulesIncludesMemory(t *testing.T) {
	dir := t.TempDir()
	if err := memoryCmd([]string{"add", "project fact", "--cwd", dir}); err != nil {
		t.Fatal(err)
	}
	ws, err := tool.NewWorkspace(dir)
	if err != nil {
		t.Fatal(err)
	}
	rules := projectRules(ws)
	if !strings.Contains(rules, "project fact") {
		t.Fatalf("projectRules = %q, want memory text", rules)
	}
}

func TestProjectRulesIncludesAgentInstructionFiles(t *testing.T) {
	dir := t.TempDir()
	createCodeDir := filepath.Join(dir, ".createcode")
	if err := os.MkdirAll(createCodeDir, 0o755); err != nil {
		t.Fatal(err)
	}
	for path, content := range map[string]string{
		filepath.Join(dir, "AGENTS.md"):                "root project instructions",
		filepath.Join(dir, "CLAUDE.md"):                "Claude-compatible project instructions",
		filepath.Join(createCodeDir, "AGENTS.md"):      "CreateCode-specific instructions",
		filepath.Join(createCodeDir, "rules", "go.md"): "file-scoped instructions",
	} {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	ws, err := tool.NewWorkspace(dir)
	if err != nil {
		t.Fatal(err)
	}
	rules := projectRules(ws)
	for _, want := range []string{"root project instructions", "Claude-compatible project instructions", "CreateCode-specific instructions"} {
		if !strings.Contains(rules, want) {
			t.Errorf("project rules do not include %q: %q", want, rules)
		}
	}
	for _, omitted := range []string{"file-scoped instructions"} {
		if strings.Contains(rules, omitted) {
			t.Errorf("project rules unexpectedly include %q: %q", omitted, rules)
		}
	}
}

func TestMemoryCmdHierarchy(t *testing.T) {
	home := isolateHomeDir(t)
	dir := t.TempDir()
	if err := memoryCmd([]string{"add", "project fact", "--cwd", dir}); err != nil {
		t.Fatal(err)
	}
	if err := memoryCmd([]string{"add", "global fact", "--scope", "global", "--cwd", dir}); err != nil {
		t.Fatal(err)
	}
	if err := memoryCmd([]string{"add", "session fact", "--scope", "session", "--session", "s1", "--cwd", dir}); err != nil {
		t.Fatal(err)
	}
	out := captureStdout(t, func() {
		if err := memoryCmd([]string{"show", "--cwd", dir, "--session", "s1"}); err != nil {
			t.Fatal(err)
		}
	})
	for _, want := range []string{"project fact", "global fact", "session fact"} {
		if !strings.Contains(out, want) {
			t.Fatalf("show missing %q:\n%s", want, out)
		}
	}
	all := captureStdout(t, func() {
		if err := memoryCmd([]string{"show", "--all", "--session", "s1", "--cwd", dir}); err != nil {
			t.Fatal(err)
		}
	})
	for _, want := range []string{"# session", "# project", "# global"} {
		if !strings.Contains(all, want) {
			t.Fatalf("show --all missing %q:\n%s", want, all)
		}
	}
	only := captureStdout(t, func() {
		if err := memoryCmd([]string{"show", "--scope", "global", "--cwd", dir}); err != nil {
			t.Fatal(err)
		}
	})
	if !strings.Contains(only, "global fact") || strings.Contains(only, "project fact") {
		t.Fatalf("show --scope global = %q", only)
	}
	if _, err := os.Stat(filepath.Join(home, ".createcode", "memory", "sessions", "s1", "memory.md")); err != nil {
		t.Fatalf("session memory: %v", err)
	}
	if err := memoryCmd([]string{"show", "--scope", "session", "--cwd", dir}); err == nil {
		t.Fatal("show --scope session without --session = nil error")
	}
	if err := memoryCmd([]string{"show", "--scope", "bogus", "--cwd", dir}); err == nil {
		t.Fatal("unknown scope = nil error")
	}
}

func TestMemoryCmdDecisionsAndFeedback(t *testing.T) {
	isolateHomeDir(t)
	dir := t.TempDir()
	captureStdout(t, func() {
		if err := memoryCmd([]string{"decisions", "add", "use sqlite", "--cwd", dir}); err != nil {
			t.Fatal(err)
		}
	})
	dup := captureStdout(t, func() {
		if err := memoryCmd([]string{"decisions", "add", "use sqlite", "--cwd", dir}); err != nil {
			t.Fatal(err)
		}
	})
	if !strings.Contains(dup, "already recorded") {
		t.Fatalf("duplicate = %q", dup)
	}
	data, err := os.ReadFile(filepath.Join(dir, ".createcode", "memory", "decisions.md"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Count(string(data), "use sqlite") != 1 {
		t.Fatalf("decisions = %q", data)
	}
	captureStdout(t, func() {
		if err := memoryCmd([]string{"feedback", "add", "be brief", "--scope", "global", "--cwd", dir}); err != nil {
			t.Fatal(err)
		}
	})
	if err := memoryCmd([]string{"feedback", "add", "--cwd", dir}); err == nil {
		t.Fatal("empty feedback add = nil error")
	}
	if err := memoryCmd([]string{"decisions", "show", "--cwd", dir}); err == nil {
		t.Fatal("decisions show = nil error")
	}
}

func TestMemoryCmdImport(t *testing.T) {
	isolateHomeDir(t)
	dir := t.TempDir()
	src := filepath.Join(t.TempDir(), "notes.md")
	if err := os.WriteFile(src, []byte("# Setup\n\nUse pnpm.\n\n- Always run tests\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	out := captureStdout(t, func() {
		if err := memoryCmd([]string{"import", src, "--cwd", dir}); err != nil {
			t.Fatal(err)
		}
	})
	if !strings.Contains(out, "2 imported, 0 skipped") {
		t.Fatalf("import = %q", out)
	}
	data, err := os.ReadFile(filepath.Join(dir, ".createcode", "memory.md"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "<!-- source: notes.md:1 -->") || !strings.Contains(string(data), "Always run tests") {
		t.Fatalf("imported file = %q", data)
	}
	again := captureStdout(t, func() {
		if err := memoryCmd([]string{"import", src, "--cwd", dir}); err != nil {
			t.Fatal(err)
		}
	})
	if !strings.Contains(again, "0 imported, 2 skipped") {
		t.Fatalf("second import = %q", again)
	}
	if err := memoryCmd([]string{"import", "--cwd", dir}); err == nil {
		t.Fatal("import without file = nil error")
	}
	if err := memoryCmd([]string{"import", filepath.Join(dir, "missing.md"), "--cwd", dir}); err == nil {
		t.Fatal("import missing file = nil error")
	}
}

func TestProjectRulesIncludesSessionMemory(t *testing.T) {
	isolateHomeDir(t)
	dir := t.TempDir()
	if err := memoryCmd([]string{"add", "session fact", "--scope", "session", "--session", "s1", "--cwd", dir}); err != nil {
		t.Fatal(err)
	}
	ws, err := tool.NewWorkspace(dir)
	if err != nil {
		t.Fatal(err)
	}
	rules := projectRulesForSession(ws, "s1")
	if !strings.Contains(rules, "session fact") {
		t.Fatalf("projectRulesForSession = %q", rules)
	}
	if strings.Contains(projectRules(ws), "session fact") {
		t.Fatal("session memory leaked into the session-less rules")
	}
}
