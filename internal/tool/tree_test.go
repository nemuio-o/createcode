package tool

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestTreeTool(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "a", "b"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, dir, filepath.Join("a", "x.txt"), "")
	writeFile(t, dir, "top.txt", "")
	writeFile(t, dir, filepath.Join(".git", "config"), "")

	ws, _ := NewWorkspace(dir)
	res, err := (TreeTool{WS: ws}).Run(context.Background(), json.RawMessage(`{"depth":3}`))
	if err != nil {
		t.Fatal(err)
	}
	out := res.Output
	for _, want := range []string{"top.txt", "a/", "b/", "x.txt"} {
		if !strings.Contains(out, want) {
			t.Fatalf("tree missing %q: %q", want, out)
		}
	}
	if strings.Contains(out, ".git") {
		t.Fatalf("tree should skip .git: %q", out)
	}

	// Depth limit hides nested entries.
	res2, err := (TreeTool{WS: ws}).Run(context.Background(), json.RawMessage(`{"depth":1}`))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(res2.Output, "x.txt") {
		t.Fatalf("depth limit not applied: %q", res2.Output)
	}

	// Escape is rejected.
	if _, err := (TreeTool{WS: ws}).Run(context.Background(), json.RawMessage(`{"path":"../outside"}`)); err == nil {
		t.Fatal("expected a workspace-escape error")
	}
}
