package tool

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestRefactorToolRewrite(t *testing.T) {
	if _, err := exec.LookPath("gofmt"); err != nil {
		t.Skip("gofmt not found in PATH")
	}
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "pkg"), 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, dir, filepath.Join("pkg", "a.go"), "package pkg\n\nfunc f() int { return foo() }\n")
	writeFile(t, dir, "notes.txt", "foo() stays\n")
	ws, err := NewWorkspace(dir)
	if err != nil {
		t.Fatal(err)
	}
	res, err := (RefactorTool{WS: ws}).Run(context.Background(), json.RawMessage(`{"rule":"foo() -> bar()"}`))
	if err != nil {
		t.Fatalf("refactor: %v", err)
	}
	if !strings.Contains(res.Output, "pkg/a.go") {
		t.Fatalf("output = %q, want pkg/a.go", res.Output)
	}
	if got := readFile(t, dir, filepath.Join("pkg", "a.go")); !strings.Contains(got, "bar()") || strings.Contains(got, "foo()") {
		t.Fatalf("a.go = %q, want foo() rewritten to bar()", got)
	}
	if got := readFile(t, dir, "notes.txt"); got != "foo() stays\n" {
		t.Fatalf("non-go file changed: %q", got)
	}
}

func TestRefactorToolDryRunAndNoChange(t *testing.T) {
	if _, err := exec.LookPath("gofmt"); err != nil {
		t.Skip("gofmt not found in PATH")
	}
	dir := t.TempDir()
	writeFile(t, dir, "a.go", "package a\n\nfunc f() int { return foo() }\n")
	ws, err := NewWorkspace(dir)
	if err != nil {
		t.Fatal(err)
	}
	res, err := (RefactorTool{WS: ws}).Run(context.Background(), json.RawMessage(`{"rule":"foo() -> bar()","dry_run":true}`))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(res.Output, "would refactor") {
		t.Fatalf("dry-run output = %q", res.Output)
	}
	if got := readFile(t, dir, "a.go"); !strings.Contains(got, "foo()") {
		t.Fatalf("dry run modified the file: %q", got)
	}

	res, err = (RefactorTool{WS: ws}).Run(context.Background(), json.RawMessage(`{"rule":"nope() -> yep()"}`))
	if err != nil {
		t.Fatal(err)
	}
	if res.Output != "no changes" {
		t.Fatalf("output = %q, want no changes", res.Output)
	}
}

func TestRefactorToolErrorsAndGlob(t *testing.T) {
	if _, err := exec.LookPath("gofmt"); err != nil {
		t.Skip("gofmt not found in PATH")
	}
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "pkg"), 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, dir, filepath.Join("pkg", "a.go"), "package pkg\n\nfunc f() int { return foo() }\n")
	writeFile(t, dir, "top.go", "package main\n\nfunc g() int { return foo() }\n")
	ws, err := NewWorkspace(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := (RefactorTool{WS: ws}).Run(context.Background(), json.RawMessage(`{"rule":"no arrow here"}`)); err == nil {
		t.Fatalf("invalid rule: err = nil, want error")
	}
	res, err := (RefactorTool{WS: ws}).Run(context.Background(), json.RawMessage(`{"rule":"foo() -> bar()","glob":"pkg/**"}`))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(res.Output, "pkg/a.go") || strings.Contains(res.Output, "top.go") {
		t.Fatalf("glob output = %q, want only pkg/a.go", res.Output)
	}
}
