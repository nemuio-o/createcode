package tasktpl

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func writeTemplate(t *testing.T, dir, name, body string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestList(t *testing.T) {
	user := t.TempDir()
	t.Setenv("CREATECODE_TEMPLATES", user)
	root := t.TempDir()

	writeTemplate(t, user, "greet.md", "user greet")
	writeTemplate(t, user, "alpha.md", "alpha")
	writeTemplate(t, user, "notes.txt", "ignored")
	writeTemplate(t, user, ".hidden.md", "ignored")
	if err := os.MkdirAll(filepath.Join(user, "dir.md"), 0o755); err != nil {
		t.Fatal(err)
	}

	names, err := List(root)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"alpha", "greet"}; !reflect.DeepEqual(names, want) {
		t.Fatalf("List() = %v, want %v", names, want)
	}

	proj := ProjectDir(root)
	writeTemplate(t, proj, "greet.md", "project greet")
	writeTemplate(t, proj, "beta.md", "beta")

	names, err = List(root)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"alpha", "beta", "greet"}; !reflect.DeepEqual(names, want) {
		t.Fatalf("List() = %v, want %v", names, want)
	}
	seen := 0
	for _, n := range names {
		if n == "greet" {
			seen++
		}
	}
	if seen != 1 {
		t.Fatalf("greet appears %d times, want 1", seen)
	}
}

func TestListMissingDirs(t *testing.T) {
	t.Setenv("CREATECODE_TEMPLATES", filepath.Join(t.TempDir(), "absent"))
	names, err := List(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if len(names) != 0 {
		t.Fatalf("List() = %v, want empty", names)
	}
}

func TestLoad(t *testing.T) {
	user := t.TempDir()
	t.Setenv("CREATECODE_TEMPLATES", user)
	root := t.TempDir()

	writeTemplate(t, user, "greet.md", "user greet")
	writeTemplate(t, user, "solo.md", "solo body")

	if got, err := Load(root, "solo"); err != nil || got != "solo body" {
		t.Fatalf("Load(user fallback) = %q, %v", got, err)
	}

	writeTemplate(t, ProjectDir(root), "greet.md", "project greet")
	if got, err := Load(root, "greet"); err != nil || got != "project greet" {
		t.Fatalf("Load(project priority) = %q, %v", got, err)
	}
	if got, err := Load(root, "greet.md"); err != nil || got != "project greet" {
		t.Fatalf("Load(.md suffix) = %q, %v", got, err)
	}

	if _, err := Load(root, "missing"); err == nil {
		t.Fatal("Load(missing) = nil error, want error")
	}
	for _, bad := range []string{"../x", "a/b", "", ".hidden"} {
		if _, err := Load(root, bad); err == nil {
			t.Fatalf("Load(%q) = nil error, want error", bad)
		}
	}
}

func TestRender(t *testing.T) {
	vars := map[string]string{"name": "Ada", "lang": "Go"}
	cases := []struct {
		in, want string
	}{
		{"Hello {{name}}", "Hello Ada"},
		{"Hello {{ name }}", "Hello Ada"},
		{"{{name}} writes {{lang}}", "Ada writes Go"},
		{"unknown {{x}} stays", "unknown {{x}} stays"},
		{"unclosed {{ name", "unclosed {{ name"},
		{"{{}}", "{{}}"},
		{"{{ }}", "{{ }}"},
	}
	for _, c := range cases {
		if got := Render(c.in, vars); got != c.want {
			t.Errorf("Render(%q) = %q, want %q", c.in, got, c.want)
		}
	}
	if got := Render("Hello {{name}}", nil); got != "Hello {{name}}" {
		t.Errorf("Render(nil vars) = %q, want unchanged", got)
	}
	if got := Render("plain {{name}}", map[string]string{}); got != "plain {{name}}" {
		t.Errorf("Render(empty vars) = %q, want unchanged", got)
	}
	// A substituted value is not re-expanded.
	if got := Render("{{a}}", map[string]string{"a": "{{x}}"}); got != "{{x}}" {
		t.Errorf("Render(value with braces) = %q, want {{x}}", got)
	}
	// Adjacent braces: {{x}} inside {{{x}}} is replaced.
	if got := Render("{{{x}}}", map[string]string{"x": "V"}); got != "{V}" {
		t.Errorf("Render({{{x}}}) = %q, want {V}", got)
	}
}
