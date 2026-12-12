package tool

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestGrepRespectsDenyPath(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "secrets"), 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, dir, filepath.Join("secrets", "a.txt"), "hit\n")
	writeFile(t, dir, "ok.txt", "hit\n")
	ws, _ := NewWorkspace(dir)
	ws.SetDenyPaths([]string{"secrets/**"})

	res, err := (GrepTool{WS: ws}).Run(context.Background(), json.RawMessage(`{"pattern":"hit"}`))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(res.Output, "secrets") {
		t.Fatalf("grep leaked a denied path: %q", res.Output)
	}
	if !strings.Contains(res.Output, "ok.txt") {
		t.Fatalf("grep missed a non-denied file: %q", res.Output)
	}
}

func TestGlobRespectsDenyPath(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "secrets"), 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, dir, filepath.Join("secrets", "a.txt"), "x")
	writeFile(t, dir, "ok.txt", "x")
	ws, _ := NewWorkspace(dir)
	ws.SetDenyPaths([]string{"secrets/**"})

	res, err := (GlobTool{WS: ws}).Run(context.Background(), json.RawMessage(`{"pattern":"secrets/*.txt"}`))
	if err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(res.Output) != "" {
		t.Fatalf("glob listed a denied path: %q", res.Output)
	}
	res2, err := (GlobTool{WS: ws}).Run(context.Background(), json.RawMessage(`{"pattern":"*.txt"}`))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(res2.Output, "ok.txt") {
		t.Fatalf("glob missed a non-denied file: %q", res2.Output)
	}
}
