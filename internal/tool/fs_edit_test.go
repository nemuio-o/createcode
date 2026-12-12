package tool

import (
	"context"
	"strings"
	"testing"
)

func runEdit(t *testing.T, ws *Workspace, args map[string]any) (Result, error) {
	t.Helper()
	return (EditTool{ws}).Run(context.Background(), mustJSON(t, args))
}

func TestEditReplacesSingleOccurrence(t *testing.T) {
	ws := mustWS(t)
	writeTestFile(t, ws.Root+"/a.txt", "alpha beta gamma\n")
	r, err := runEdit(t, ws, map[string]any{"path": "a.txt", "old": "beta gamma", "new": "delta gamma"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(r.Output, "replaced 1 occurrence(s)") {
		t.Fatalf("output = %q", r.Output)
	}
	if got := readTestFile(t, ws.Root+"/a.txt"); got != "alpha delta gamma\n" {
		t.Fatalf("content = %q", got)
	}
}

func TestEditRejectsMultipleMatchesWithoutChangingFile(t *testing.T) {
	ws := mustWS(t)
	content := "token-123 one\ntoken-123 two\n"
	writeTestFile(t, ws.Root+"/a.txt", content)
	_, err := runEdit(t, ws, map[string]any{"path": "a.txt", "old": "token-123", "new": "token-456"})
	if err == nil {
		t.Fatal("expected multiple matches to be rejected")
	}
	msg := err.Error()
	if !strings.Contains(msg, "2 locations") || !strings.Contains(msg, "longer old string") {
		t.Fatalf("error = %q", msg)
	}
	if got := readTestFile(t, ws.Root+"/a.txt"); got != content {
		t.Fatalf("content changed to %q", got)
	}
}

func TestEditAllReplacesEveryOccurrence(t *testing.T) {
	ws := mustWS(t)
	writeTestFile(t, ws.Root+"/a.txt", "token-123 one\ntoken-123 two\n")
	r, err := runEdit(t, ws, map[string]any{"path": "a.txt", "old": "token-123", "new": "token-456", "all": true})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(r.Output, "replaced 2 occurrence(s)") {
		t.Fatalf("output = %q", r.Output)
	}
	if got := readTestFile(t, ws.Root+"/a.txt"); got != "token-456 one\ntoken-456 two\n" {
		t.Fatalf("content = %q", got)
	}
}

func TestEditMissingStringErrors(t *testing.T) {
	ws := mustWS(t)
	writeTestFile(t, ws.Root+"/a.txt", "alpha beta gamma\n")
	if _, err := runEdit(t, ws, map[string]any{"path": "a.txt", "old": "not present here", "new": "x"}); err == nil || !strings.Contains(err.Error(), "not found") {
		t.Fatalf("error = %v", err)
	}
}

func TestEditRejectsShortAnchor(t *testing.T) {
	ws := mustWS(t)
	content := "hello world\n"
	writeTestFile(t, ws.Root+"/a.txt", content)
	_, err := runEdit(t, ws, map[string]any{"path": "a.txt", "old": "world", "new": "there"})
	if err == nil {
		t.Fatal("expected short anchor to be rejected")
	}
	if !strings.Contains(err.Error(), "too short") || !strings.Contains(err.Error(), "force:true") {
		t.Fatalf("error = %q", err.Error())
	}
	if got := readTestFile(t, ws.Root+"/a.txt"); got != content {
		t.Fatalf("content changed to %q", got)
	}
}

func TestEditForceAllowsShortAnchor(t *testing.T) {
	ws := mustWS(t)
	writeTestFile(t, ws.Root+"/a.txt", "hello world\n")
	if _, err := runEdit(t, ws, map[string]any{"path": "a.txt", "old": "world", "new": "there", "force": true}); err != nil {
		t.Fatal(err)
	}
	if got := readTestFile(t, ws.Root+"/a.txt"); got != "hello there\n" {
		t.Fatalf("content = %q", got)
	}
}

func TestEditLineBypassesShortAnchorAndScopesSearch(t *testing.T) {
	ws := mustWS(t)
	writeTestFile(t, ws.Root+"/a.txt", "world\nworld\n")
	if _, err := runEdit(t, ws, map[string]any{"path": "a.txt", "old": "world", "new": "there", "line": 2}); err != nil {
		t.Fatal(err)
	}
	if got := readTestFile(t, ws.Root+"/a.txt"); got != "world\nthere\n" {
		t.Fatalf("content = %q", got)
	}
}

func TestEditLinePastEndErrors(t *testing.T) {
	ws := mustWS(t)
	writeTestFile(t, ws.Root+"/a.txt", "one\ntwo")
	if _, err := runEdit(t, ws, map[string]any{"path": "a.txt", "old": "two", "new": "three", "line": 3}); err == nil || !strings.Contains(err.Error(), "past the end") {
		t.Fatalf("error = %v", err)
	}
}

func TestEditKeepsEditorConfigAndAutoFormatCombination(t *testing.T) {
	enableAutoFormat(t)
	ws := mustWS(t)
	writeTestFile(t, ws.Root+"/.editorconfig", "[*]\nend_of_line = crlf\ninsert_final_newline = true\n")
	writeTestFile(t, ws.Root+"/main.go", "package main\r\n\nfunc f() int {\r\n\treturn 1\n}\r\n")
	r, err := runEdit(t, ws, map[string]any{"path": "main.go", "old": "return 1", "new": "return    1"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(r.Output, "format: gofmt applied") {
		t.Fatalf("output = %q", r.Output)
	}
	want := "package main\r\n\r\nfunc f() int {\r\n\treturn 1\r\n}\r\n"
	got := readTestFile(t, ws.Root+"/main.go")
	if got != want {
		t.Fatalf("content = %q, want %q", got, want)
	}
	if strings.Contains(strings.ReplaceAll(got, "\r\n", ""), "\n") {
		t.Fatalf("formatter introduced bare LF: %q", got)
	}
}
