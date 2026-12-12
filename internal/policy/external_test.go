package policy

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func writePolicyFile(t *testing.T, path string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestExternalAllowsOnlyConfiguredTrees(t *testing.T) {
	ext, outside := t.TempDir(), t.TempDir()
	e := NewExternal(t.TempDir())
	if err := e.Add(ext); err != nil {
		t.Fatal(err)
	}
	writePolicyFile(t, filepath.Join(ext, "sub", "note.txt"))
	writePolicyFile(t, filepath.Join(outside, "note.txt"))

	for _, tc := range []struct {
		path string
		want bool
	}{
		{filepath.Join(ext, "new.txt"), true},
		{filepath.Join(ext, "sub", "note.txt"), true},
		{filepath.Join(outside, "note.txt"), false},
		{filepath.Join(ext, "..", "sibling.txt"), false},
	} {
		if got := e.Allowed(tc.path); got != tc.want {
			t.Errorf("Allowed(%q) = %v, want %v", tc.path, got, tc.want)
		}
	}
}

func TestExternalHomeExpansion(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	e := NewExternal(t.TempDir())
	if err := e.Add("~/docs"); err != nil {
		t.Fatal(err)
	}
	if err := e.Add("$HOME/shared"); err != nil {
		t.Fatal(err)
	}
	if !e.Allowed(filepath.Join(home, "docs", "a.txt")) {
		t.Fatal("~/docs was not expanded")
	}
	if !e.Allowed(filepath.Join(home, "shared", "b.txt")) {
		t.Fatal("$HOME/shared was not expanded")
	}
	if e.Allowed(filepath.Join(home, "other", "c.txt")) {
		t.Fatal("an unlisted home directory was allowed")
	}
}

func TestExternalGlobLevels(t *testing.T) {
	ext := t.TempDir()
	writePolicyFile(t, filepath.Join(ext, "a", "top.txt"))
	writePolicyFile(t, filepath.Join(ext, "a", "b", "deep.txt"))

	one := NewExternal(t.TempDir())
	if err := one.Add(filepath.Join(ext, "*", "top.txt")); err != nil {
		t.Fatal(err)
	}
	if !one.Allowed(filepath.Join(ext, "a", "top.txt")) {
		t.Fatal("single-level glob did not match")
	}
	if one.Allowed(filepath.Join(ext, "a", "b", "top.txt")) {
		t.Fatal("single-level glob matched two levels")
	}

	recursive := NewExternal(t.TempDir())
	if err := recursive.Add(filepath.Join(ext, "**", "deep.txt")); err != nil {
		t.Fatal(err)
	}
	if !recursive.Allowed(filepath.Join(ext, "a", "b", "deep.txt")) {
		t.Fatal("recursive glob did not match nested path")
	}
}

func TestExternalSymlinkEscape(t *testing.T) {
	ext, outside := t.TempDir(), t.TempDir()
	secret := filepath.Join(outside, "secret.txt")
	writePolicyFile(t, secret)
	link := filepath.Join(ext, "link")
	if err := os.Symlink(outside, link); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	e := NewExternal(t.TempDir())
	if err := e.Add(filepath.Join(ext, "**")); err != nil {
		t.Fatal(err)
	}
	if e.Allowed(filepath.Join(link, "secret.txt")) {
		t.Fatal("a symlink escaped the allowed directory")
	}
	if e.Allowed(secret) {
		t.Fatal("a direct outside path was allowed")
	}
}

func TestExternalUNCPath(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("UNC paths are Windows-specific")
	}
	e := NewExternal(t.TempDir())
	if err := e.Add(`\\server\share\allowed`); err != nil {
		t.Fatal(err)
	}
	if !e.Allowed(`\\server\share\allowed\sub\file.txt`) {
		t.Fatal("UNC path under the allowed share was rejected")
	}
	if e.Allowed(`\\server\share\other\file.txt`) {
		t.Fatal("UNC path outside the allowed share was allowed")
	}
}

func TestExternalWindowsCaseInsensitive(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("path folding is Windows-specific")
	}
	ext := t.TempDir()
	e := NewExternal(t.TempDir())
	if err := e.Add(strings.ToUpper(ext)); err != nil {
		t.Fatal(err)
	}
	if !e.Allowed(filepath.Join(strings.ToLower(ext), "File.TXT")) {
		t.Fatal("case-insensitive comparison failed")
	}
}

func TestExternalWindowsVerbatimPrefix(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("verbatim paths are Windows-specific")
	}
	ext := t.TempDir()
	e := NewExternal(t.TempDir())
	if err := e.Add(ext); err != nil {
		t.Fatal(err)
	}
	if !e.Allowed(`\\?\` + filepath.Join(ext, "note.txt")) {
		t.Fatal(`\\?\ path was not normalized`)
	}
}

func TestExternalEntriesAreCanonicalAndDeduplicated(t *testing.T) {
	ext := t.TempDir()
	e := NewExternal(t.TempDir())
	if err := e.Add(ext); err != nil {
		t.Fatal(err)
	}
	duplicate := ext
	if runtime.GOOS == "windows" {
		duplicate = strings.ToUpper(ext)
	}
	if err := e.Add("  " + duplicate + "  "); err != nil {
		t.Fatal(err)
	}
	if got := len(e.Entries()); got != 1 {
		t.Fatalf("entries = %d, want 1: %v", got, e.Entries())
	}
}

func TestReadOnlyRootsAreReadableButNotWritable(t *testing.T) {
	root := t.TempDir()
	cache := t.TempDir()
	e := NewExternal(root)
	if err := e.AddReadOnly(cache); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(cache, "golang.org", "x", "sys", "syscall.go")
	if !e.ReadOnlyAllowed(target) {
		t.Fatal("read-only root should allow reads")
	}
	if e.Allowed(target) {
		t.Fatal("read-only root must not enter the write allowlist")
	}
	if e.ReadOnlyAllowed(filepath.Join(t.TempDir(), "elsewhere.txt")) {
		t.Fatal("unrelated path must not be readable")
	}
}

func TestDefaultReadOnlyRootsResolveToDirectories(t *testing.T) {
	for _, dir := range DefaultReadOnlyRoots() {
		info, err := os.Stat(dir)
		if err != nil || !info.IsDir() {
			t.Fatalf("default read-only root %q is not a directory", dir)
		}
	}
}
