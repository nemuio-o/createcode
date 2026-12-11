package tool

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSkipProtected(t *testing.T) {
	for rel, want := range map[string]bool{
		".git/hooks/pre-commit":                     false,
		".git/modules/lib":                          false,
		".git/modules/lib/hooks/pre-commit":         false,
		".git/modules/lib/config":                   false,
		".git/modules/lib/objects/ab/cdef":          true,
		".git/modules/lib/modules/sub/hooks/x":      false,
		".git/modules/lib/modules/sub/objects/pack": true,
		".claude/worktrees/feature/src/main.go":     true,
		".claude/settings.json":                     false,
		".createcode/createcode.db-wal":             true,
		".createcode/sandbox-undone/x":              true,
		".createcode/permissions":                   false,
	} {
		if got := skipProtected(rel); got != want {
			t.Errorf("skipProtected(%q) = %v, want %v", rel, got, want)
		}
	}
}

// TestShellProtectionRestore checks the after-run step on its own: changed
// protected files come back, added ones go, and the overwritten content is
// kept under .createcode/sandbox-undone.
func TestShellProtectionRestore(t *testing.T) {
	root := t.TempDir()
	mk := func(rel, body string) {
		t.Helper()
		abs := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(abs, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	mk(".git/hooks/pre-push", "original\n")
	mk(".git/objects/aa/bb", "object\n")
	mk(".vscode/settings.json", "{}\n")
	mk("src/main.go", "package main\n")
	p, err := snapshotShellProtection(root)
	if err != nil {
		t.Fatal(err)
	}

	mk(".vscode/settings.json", "{\"edited\":true}\n")
	mk(".git/hooks/pre-commit", "planted\n")
	mk(".github/workflows/ci.yml", "planted\n")
	mk(".env.local", "X=1\n")
	mk(".git/objects/cc/dd", "new object\n")
	mk("src/main.go", "package main // edited\n")
	if err := os.Remove(filepath.Join(root, ".git", "hooks", "pre-push")); err != nil {
		t.Fatal(err)
	}

	changed, kept := p.restore()
	for _, want := range []string{".vscode/settings.json", ".git/hooks/pre-commit", ".github/workflows", ".env.local", ".git/hooks/pre-push"} {
		found := false
		for _, c := range changed {
			if c == want || strings.HasPrefix(c, want+"/") {
				found = true
			}
		}
		if !found {
			t.Errorf("changed %v does not include %s", changed, want)
		}
	}
	read := func(rel string) string {
		data, _ := os.ReadFile(filepath.Join(root, filepath.FromSlash(rel)))
		return string(data)
	}
	if read(".vscode/settings.json") != "{}\n" || read(".git/hooks/pre-push") != "original\n" {
		t.Fatalf("protected files not restored: %q %q", read(".vscode/settings.json"), read(".git/hooks/pre-push"))
	}
	for _, rel := range []string{".git/hooks/pre-commit", ".github/workflows", ".env.local"} {
		if _, err := os.Lstat(filepath.Join(root, filepath.FromSlash(rel))); !os.IsNotExist(err) {
			t.Errorf("%s was not removed: %v", rel, err)
		}
	}
	if read(".git/objects/cc/dd") != "new object\n" || read("src/main.go") != "package main // edited\n" {
		t.Fatal("restore touched paths outside the protected set")
	}
	if !strings.HasPrefix(kept, ".createcode/sandbox-undone/") {
		t.Fatalf("kept = %q", kept)
	}
	if got := read(kept + "/.vscode/settings.json"); got != "{\"edited\":true}\n" {
		t.Fatalf("overwritten content not kept: %q", got)
	}
	// The backup folder itself is not checked by the next run.
	next, err := snapshotShellProtection(root)
	if err != nil {
		t.Fatal(err)
	}
	mk(".createcode/sandbox-undone/other/x", "kept\n")
	if again, _ := next.restore(); len(again) != 0 {
		t.Fatalf("second restore changed %v", again)
	}
}
