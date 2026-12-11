package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeTemplateFile(t *testing.T, dir, name, body string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestTemplateCmd(t *testing.T) {
	user := t.TempDir()
	t.Setenv("CREATECODE_TEMPLATES", user)
	proj := t.TempDir()
	writeTemplateFile(t, filepath.Join(proj, ".createcode", "templates"), "greet.md", "Hello {{name}}\n")

	out := captureStdout(t, func() {
		if err := templateCmd([]string{"list", "--cwd", proj}); err != nil {
			t.Fatal(err)
		}
	})
	if !strings.Contains(out, "greet") {
		t.Fatalf("list output = %q, want substring greet", out)
	}

	out = captureStdout(t, func() {
		if err := templateCmd([]string{"show", "greet", "--cwd", proj}); err != nil {
			t.Fatal(err)
		}
	})
	if !strings.Contains(out, "Hello {{name}}") {
		t.Fatalf("show output = %q, want body", out)
	}

	out = captureStdout(t, func() {
		if err := templateCmd([]string{"path", "--cwd", proj}); err != nil {
			t.Fatal(err)
		}
	})
	if !strings.Contains(out, "project:") || !strings.Contains(out, "user:") {
		t.Fatalf("path output = %q, want project: and user:", out)
	}

	if err := templateCmd([]string{"show"}); err == nil {
		t.Fatal("show without name: nil error, want error")
	}
	if err := templateCmd([]string{"nope"}); err == nil {
		t.Fatal("unknown subcommand: nil error, want error")
	}
}

// list with no templates prints nothing to stdout and is not an error.
func TestTemplateCmdListEmpty(t *testing.T) {
	t.Setenv("CREATECODE_TEMPLATES", t.TempDir())
	out := captureStdout(t, func() {
		if err := templateCmd([]string{"list", "--cwd", t.TempDir()}); err != nil {
			t.Fatal(err)
		}
	})
	if strings.TrimSpace(out) != "" {
		t.Fatalf("empty list out = %q, want empty", out)
	}
}

func TestParseVars(t *testing.T) {
	got, err := parseVars([]string{"a=1", "b=2 3"})
	if err != nil {
		t.Fatal(err)
	}
	if got["a"] != "1" || got["b"] != "2 3" {
		t.Fatalf("parseVars() = %v, want a=1 b=2 3", got)
	}
	if _, err := parseVars([]string{"nope"}); err == nil {
		t.Fatal("parseVars(nope): nil error, want error")
	}
}

func TestTemplatePrompt(t *testing.T) {
	user := t.TempDir()
	t.Setenv("CREATECODE_TEMPLATES", user)
	proj := t.TempDir()
	writeTemplateFile(t, filepath.Join(proj, ".createcode", "templates"), "greet.md", "Hello {{name}}\n")

	got, err := templatePrompt(proj, "greet", map[string]string{"name": "Ada"}, "extra")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(got, "Hello Ada\n\nextra") {
		t.Fatalf("templatePrompt() = %q, want Hello Ada\\n\\nextra", got)
	}

	got, err = templatePrompt(proj, "greet", nil, "")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(got, "Hello {{name}}") {
		t.Fatalf("templatePrompt(nil vars) = %q, want placeholder unchanged", got)
	}
}

// runCmd errors before any provider call when template flags are misused.
func TestRunCmdTemplateErrors(t *testing.T) {
	t.Setenv("CREATECODE_TEMPLATES", t.TempDir())
	proj := t.TempDir()
	if err := runCmd([]string{"--var", "a=1", "hello"}); err == nil || !strings.Contains(err.Error(), "--var requires --template") {
		t.Fatalf("--var without --template: err = %v", err)
	}
	if err := runCmd([]string{"--template", "nope", "--cwd", proj}); err == nil || !strings.Contains(err.Error(), "not found") {
		t.Fatalf("missing template: err = %v", err)
	}
}
