package tool

import (
	"os"
	"path/filepath"
	"testing"
)

func TestPathWithinRoot(t *testing.T) {
	root := filepath.Join(string(filepath.Separator), "ws")
	if !pathWithinRoot(root, root) {
		t.Fatalf("root should be within itself")
	}
	if !pathWithinRoot(root, filepath.Join(root, "a", "b")) {
		t.Fatalf("child should be within root")
	}
	if pathWithinRoot(root, filepath.Join(string(filepath.Separator), "elsewhere")) {
		t.Fatalf("sibling should not be within root")
	}
}

func TestResolveNestedNonexistent(t *testing.T) {
	dir := t.TempDir()
	ws, err := NewWorkspace(dir)
	if err != nil {
		t.Fatal(err)
	}
	abs, err := ws.Resolve(filepath.Join("a", "b", "c.txt"))
	if err != nil {
		t.Fatalf("Resolve nested nonexistent: %v", err)
	}
	if abs != filepath.Join(dir, "a", "b", "c.txt") {
		t.Fatalf("abs = %q", abs)
	}
	for _, bad := range []string{"../escape", "a/../../escape"} {
		if _, err := ws.Resolve(bad); err == nil {
			t.Fatalf("Resolve(%q) = nil error, want escape error", bad)
		}
	}
}

func TestResolveSymlinkEscape(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	link := filepath.Join(root, "link")
	if err := os.Symlink(outside, link); err != nil {
		t.Skipf("cannot create symlink: %v", err)
	}
	ws, err := NewWorkspace(root)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ws.Resolve("link"); err == nil {
		t.Fatalf("Resolve(symlink to outside) = nil error, want escape error")
	}
	// The gap: a not-yet-existing file under a symlinked directory must be rejected.
	if _, err := ws.Resolve(filepath.Join("link", "new.txt")); err == nil {
		t.Fatalf("Resolve(link/new.txt) = nil error, want escape error")
	}
}
