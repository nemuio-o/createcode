package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeAgentFile(t *testing.T, dir, name, content string) {
	t.Helper()
	ad := filepath.Join(dir, ".createcode", "agents")
	if err := os.MkdirAll(ad, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(ad, name+".md"), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// isolateHome keeps the user agent dir out of these tests.
func isolateHome(t *testing.T) {
	t.Helper()
	tmp := t.TempDir()
	t.Setenv("HOME", tmp)
	t.Setenv("USERPROFILE", tmp)
}

func TestLoadAgentFilePrecedence(t *testing.T) {
	isolateHome(t)
	dir := t.TempDir()
	writeAgentFile(t, dir, "rev", "---\nmodel: my-model\nmode: plan\n---\nYou are a reviewer.")

	def, err := loadAgent(dir, "rev")
	if err != nil {
		t.Fatal(err)
	}
	if def.Model != "my-model" || def.Mode != "plan" {
		t.Fatalf("def = %+v", def)
	}
	if !strings.Contains(def.System, "reviewer") {
		t.Fatalf("System = %q", def.System)
	}

	t.Setenv("CREATECODE_DB", filepath.Join(t.TempDir(), "cc.db"))
	if _, err := loadAgent(dir, "nope"); err == nil {
		t.Fatal("expected error for missing agent")
	}
}

func TestAgentsListIncludesFile(t *testing.T) {
	isolateHome(t)
	t.Setenv("CREATECODE_DB", filepath.Join(t.TempDir(), "cc.db"))
	dir := t.TempDir()
	writeAgentFile(t, dir, "rev", "Just a prompt.")

	out := captureStdout(t, func() {
		if err := listAgentsCmd([]string{"--cwd", dir}); err != nil {
			t.Errorf("listAgentsCmd: %v", err)
		}
	})
	if !strings.Contains(out, "rev") || !strings.Contains(out, "(file)") {
		t.Fatalf("out = %q", out)
	}

	if err := listAgentsCmd([]string{"--nope"}); err == nil {
		t.Fatal("expected error for unknown flag")
	}
}

func TestLoadAgentBuiltin(t *testing.T) {
	isolateHome(t)
	t.Setenv("CREATECODE_DB", filepath.Join(t.TempDir(), "cc.db"))
	dir := t.TempDir()
	def, err := loadAgent(dir, "reviewer")
	if err != nil {
		t.Fatalf("loadAgent(reviewer): %v", err)
	}
	if def.Name != "reviewer" || def.Mode != "plan" || def.System == "" {
		t.Fatalf("def = %+v", def)
	}
}

func TestAgentsListIncludesBuiltin(t *testing.T) {
	isolateHome(t)
	t.Setenv("CREATECODE_DB", filepath.Join(t.TempDir(), "cc.db"))
	dir := t.TempDir()
	out := captureStdout(t, func() {
		if err := listAgentsCmd([]string{"--cwd", dir}); err != nil {
			t.Errorf("listAgentsCmd: %v", err)
		}
	})
	for _, want := range []string{"reviewer", "tester", "docs", "(builtin)"} {
		if !strings.Contains(out, want) {
			t.Fatalf("out=%q missing %q", out, want)
		}
	}

	// A DB agent with the same name shadows the preset (no duplicate line).
	if err := agentsAddCmd([]string{"--name", "reviewer", "--model", "m1"}); err != nil {
		t.Fatalf("agentsAddCmd: %v", err)
	}
	out = captureStdout(t, func() {
		if err := listAgentsCmd([]string{"--cwd", dir}); err != nil {
			t.Errorf("listAgentsCmd: %v", err)
		}
	})
	if strings.Count(out, "reviewer") != 1 {
		t.Fatalf("out=%q, want reviewer listed once", out)
	}
}
