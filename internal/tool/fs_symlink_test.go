package tool

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A symlink inside the workspace that points outside it must not let grep read
// (or leak the contents of) the target file.
func TestGrepSkipsSymlinkEscape(t *testing.T) {
	out := t.TempDir()
	outside := filepath.Join(out, "secret.txt")
	if err := os.WriteFile(outside, []byte("TOPSECRET\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	ws, _ := NewWorkspace(dir)
	writeFile(t, dir, "normal.txt", "TOPSECRET\n")
	if err := os.Symlink(outside, filepath.Join(dir, "link.txt")); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}

	res, err := (GrepTool{WS: ws}).Run(context.Background(), json.RawMessage(`{"pattern":"TOPSECRET"}`))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(res.Output, "link.txt") {
		t.Fatalf("grep read a file through a symlink escaping the workspace: %q", res.Output)
	}
	if !strings.Contains(res.Output, "normal.txt") {
		t.Fatalf("grep missed a regular file: %q", res.Output)
	}
}

// A symlink inside the workspace that points outside it must not be listed by glob.
func TestGlobSkipsSymlinkEscape(t *testing.T) {
	out := t.TempDir()
	outside := filepath.Join(out, "secret.txt")
	if err := os.WriteFile(outside, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	ws, _ := NewWorkspace(dir)
	writeFile(t, dir, "normal.txt", "x")
	if err := os.Symlink(outside, filepath.Join(dir, "link.txt")); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}

	res, err := (GlobTool{WS: ws}).Run(context.Background(), json.RawMessage(`{"pattern":"*.txt"}`))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(res.Output, "link.txt") {
		t.Fatalf("glob listed a symlink escaping the workspace: %q", res.Output)
	}
	if !strings.Contains(res.Output, "normal.txt") {
		t.Fatalf("glob missed a regular file: %q", res.Output)
	}
}
