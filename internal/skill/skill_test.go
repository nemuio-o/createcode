package skill

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDiscoverAndParse(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "hello")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	content := "---\nname: hello\ndescription: greet\n---\n# Hello\nbody here\n"
	if err := os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	skills := Discover(root)
	if len(skills) != 1 {
		t.Fatalf("found %d skills", len(skills))
	}
	if skills[0].Name != "hello" || skills[0].Description != "greet" {
		t.Fatalf("parsed = %+v", skills[0])
	}
	if !strings.Contains(skills[0].Body, "body here") {
		t.Fatalf("body = %q", skills[0].Body)
	}
}

func TestDiscoverSkipsDirectoriesWithoutSkill(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "empty"), 0o755); err != nil {
		t.Fatal(err)
	}
	if got := Discover(root); len(got) != 0 {
		t.Fatalf("expected no skills, got %d", len(got))
	}
}
