package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestEnsureScaffold(t *testing.T) {
	dir := t.TempDir()
	created, err := ensureScaffold(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(created) != 2 {
		t.Fatalf("created = %v, want 2 paths", created)
	}
	for _, p := range created {
		if _, err := os.Stat(p); err != nil {
			t.Fatalf("stat %s: %v", p, err)
		}
	}
	// An existing config is preserved across a second run.
	cfgPath := filepath.Join(dir, ".createcode", "config")
	if err := os.WriteFile(cfgPath, []byte("model = custom\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	again, err := ensureScaffold(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(again) != 0 {
		t.Fatalf("second ensureScaffold created %v, want none", again)
	}
	b, err := os.ReadFile(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(b) != "model = custom\n" {
		t.Fatalf("config was overwritten: %q", b)
	}
}

func TestOnboardCmd(t *testing.T) {
	t.Setenv("CREATECODE_USER_CONFIG", filepath.Join(t.TempDir(), "none"))
	t.Setenv("CREATECODE_API_KEY", "k")
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "package.json"), []byte(`{"scripts":{"dev":"vite"}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	out := captureStdout(t, func() {
		if err := onboardCmd([]string{"--cwd", dir}); err != nil {
			t.Fatalf("onboardCmd: %v", err)
		}
	})
	if !strings.Contains(out, "api key: set") || !strings.Contains(out, ".createcode") {
		t.Fatalf("out = %q", out)
	}
	if !strings.Contains(out, "dev server detected") || !strings.Contains(out, "project: node") {
		t.Fatalf("out = %q, want dev detection and project kind", out)
	}
	if _, err := os.Stat(filepath.Join(dir, ".createcode", "config")); err != nil {
		t.Fatalf("config not created: %v", err)
	}

	out = captureStdout(t, func() {
		if err := onboardCmd([]string{"--cwd", dir, "--json"}); err != nil {
			t.Fatalf("onboardCmd --json: %v", err)
		}
	})
	var parsed map[string]any
	if err := json.Unmarshal([]byte(out), &parsed); err != nil {
		t.Fatalf("json = %q: %v", out, err)
	}
	if parsed["api_key"] != "set" {
		t.Fatalf("json api_key = %v, want set", parsed["api_key"])
	}
	if parsed["dev"] != true {
		t.Fatalf("json dev = %v, want true", parsed["dev"])
	}
	if arr, ok := parsed["created"].([]any); !ok || len(arr) != 0 {
		t.Fatalf("json created = %#v, want empty array", parsed["created"])
	}
}

func TestOnboardCmdMissingKey(t *testing.T) {
	t.Setenv("CREATECODE_USER_CONFIG", filepath.Join(t.TempDir(), "none"))
	t.Setenv("CREATECODE_API_KEY", "")
	t.Setenv("COMMANDCODE_API_KEY", "")
	dir := t.TempDir()
	out := captureStdout(t, func() {
		if err := onboardCmd([]string{"--cwd", dir}); err != nil {
			t.Fatalf("onboardCmd: %v", err)
		}
	})
	if !strings.Contains(out, "api key: MISSING") {
		t.Fatalf("out = %q", out)
	}
}

func TestOnboardCmdErrors(t *testing.T) {
	if err := onboardCmd([]string{"--nope"}); err == nil {
		t.Fatal("unknown flag = nil error")
	}
	if err := onboardCmd([]string{"--cwd="}); err == nil {
		t.Fatal("empty --cwd = nil error")
	}
}
