package tool

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeFile(t *testing.T, dir, name, content string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func readFile(t *testing.T, dir, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(dir, name))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestReplaceLiteralWithGlob(t *testing.T) {
	dir := t.TempDir()
	ws, err := NewWorkspace(dir)
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, dir, "a.txt", "foo foo\n")
	writeFile(t, dir, "b.txt", "foo\n")
	writeFile(t, dir, "c.md", "foo\n")

	rt := ReplaceTool{WS: ws}
	if !rt.RequiresApproval() {
		t.Fatal("replace must require approval")
	}
	args, _ := json.Marshal(map[string]any{"pattern": "foo", "replacement": "bar", "glob": "*.txt"})
	res, err := rt.Run(context.Background(), args)
	if err != nil {
		t.Fatal(err)
	}
	if readFile(t, dir, "a.txt") != "bar bar\n" || readFile(t, dir, "b.txt") != "bar\n" {
		t.Fatalf("txt files not replaced: a=%q b=%q", readFile(t, dir, "a.txt"), readFile(t, dir, "b.txt"))
	}
	if readFile(t, dir, "c.md") != "foo\n" {
		t.Fatal("non-matching glob was modified")
	}
	if !strings.Contains(res.Output, "3 occurrence(s) in 2 file(s)") {
		t.Fatalf("summary = %q", res.Output)
	}
}

func TestReplaceRegex(t *testing.T) {
	dir := t.TempDir()
	ws, _ := NewWorkspace(dir)
	writeFile(t, dir, "x.go", "ab ac ad\n")
	rt := ReplaceTool{WS: ws}
	args, _ := json.Marshal(map[string]any{"pattern": "a.", "replacement": "Z", "regex": true, "glob": "*.go"})
	if _, err := rt.Run(context.Background(), args); err != nil {
		t.Fatal(err)
	}
	if got := readFile(t, dir, "x.go"); got != "Z Z Z\n" {
		t.Fatalf("regex replace = %q", got)
	}
}

func TestReplaceRejectsEscapeAndEmpty(t *testing.T) {
	dir := t.TempDir()
	ws, _ := NewWorkspace(dir)
	rt := ReplaceTool{WS: ws}
	esc, _ := json.Marshal(map[string]any{"pattern": "x", "replacement": "y", "path": "../outside"})
	if _, err := rt.Run(context.Background(), esc); err == nil {
		t.Fatal("expected a workspace-escape error")
	}
	empty, _ := json.Marshal(map[string]any{"pattern": "", "replacement": "y"})
	if _, err := rt.Run(context.Background(), empty); err == nil {
		t.Fatal("expected an empty-pattern error")
	}
}

func TestReplaceMaxFilesStops(t *testing.T) {
	dir := t.TempDir()
	ws, _ := NewWorkspace(dir)
	for _, n := range []string{"a", "b", "c", "d"} {
		writeFile(t, dir, n+".txt", "hit\n")
	}
	rt := ReplaceTool{WS: ws}
	args, _ := json.Marshal(map[string]any{"pattern": "hit", "replacement": "done", "glob": "*.txt", "max_files": 2})
	res, err := rt.Run(context.Background(), args)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(res.Output, "max_files=2") {
		t.Fatalf("expected a max_files notice: %q", res.Output)
	}
	changed := 0
	for _, n := range []string{"a", "b", "c", "d"} {
		if readFile(t, dir, n+".txt") == "done\n" {
			changed++
		}
	}
	if changed != 2 {
		t.Fatalf("changed %d files, want 2", changed)
	}
}

func TestReplaceMaxFilesExactNoTruncation(t *testing.T) {
	dir := t.TempDir()
	ws, _ := NewWorkspace(dir)
	writeFile(t, dir, "a.txt", "hit\n")
	writeFile(t, dir, "b.txt", "hit\n")
	rt := ReplaceTool{WS: ws}
	args, _ := json.Marshal(map[string]any{"pattern": "hit", "replacement": "done", "glob": "*.txt", "max_files": 2})
	res, err := rt.Run(context.Background(), args)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(res.Output, "max_files") {
		t.Fatalf("an exact match must not report truncation: %q", res.Output)
	}
}

func TestReplaceSkipsSymlink(t *testing.T) {
	out := t.TempDir()
	outside := filepath.Join(out, "secret.txt")
	if err := os.WriteFile(outside, []byte("hit\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	ws, _ := NewWorkspace(dir)
	writeFile(t, dir, "normal.txt", "hit\n")
	if err := os.Symlink(outside, filepath.Join(dir, "link.txt")); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	rt := ReplaceTool{WS: ws}
	args, _ := json.Marshal(map[string]any{"pattern": "hit", "replacement": "done", "glob": "*.txt"})
	if _, err := rt.Run(context.Background(), args); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(outside); string(got) != "hit\n" {
		t.Fatalf("a file outside the workspace was modified through a symlink: %q", got)
	}
	if readFile(t, dir, "normal.txt") != "done\n" {
		t.Fatal("regular file was not replaced")
	}
}

func TestReplaceExcludesGitAndBinary(t *testing.T) {
	dir := t.TempDir()
	ws, _ := NewWorkspace(dir)
	if err := os.MkdirAll(filepath.Join(dir, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, dir, filepath.Join(".git", "config"), "hit\n")
	if err := os.WriteFile(filepath.Join(dir, "bin.dat"), []byte("hit\x00hit"), 0o644); err != nil {
		t.Fatal(err)
	}
	writeFile(t, dir, "code.txt", "hit\n")
	rt := ReplaceTool{WS: ws}
	args, _ := json.Marshal(map[string]any{"pattern": "hit", "replacement": "done"})
	if _, err := rt.Run(context.Background(), args); err != nil {
		t.Fatal(err)
	}
	if readFile(t, dir, filepath.Join(".git", "config")) != "hit\n" {
		t.Fatal(".git must be excluded")
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "bin.dat")); string(b) != "hit\x00hit" {
		t.Fatal("binary file must be excluded")
	}
	if readFile(t, dir, "code.txt") != "done\n" {
		t.Fatal("normal file was not replaced")
	}
}

func TestWorkspaceDenyPathsFromPermissions(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, ".createcode"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".createcode", "permissions"), []byte("deny_path=secrets/**\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	ws, err := NewWorkspace(dir)
	if err != nil {
		t.Fatal(err)
	}
	if !ws.denied("secrets/a.txt") {
		t.Fatal("secrets/a.txt should be denied")
	}
	if ws.denied("src/a.txt") {
		t.Fatal("src/a.txt should not be denied")
	}
}

func TestReadWriteEditRespectDenyPath(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "secrets"), 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, dir, filepath.Join("secrets", "a.txt"), "x")
	ws, _ := NewWorkspace(dir)
	ws.SetDenyPaths([]string{"secrets/**"})

	if _, err := (ReadTool{WS: ws}).Run(context.Background(), json.RawMessage(`{"path":"secrets/a.txt"}`)); err == nil {
		t.Fatal("read of a denied path must error")
	}
	if _, err := (WriteTool{WS: ws}).Run(context.Background(), json.RawMessage(`{"path":"secrets/b.txt","content":"y"}`)); err == nil {
		t.Fatal("write to a denied path must error")
	}
	if _, err := (EditTool{WS: ws}).Run(context.Background(), json.RawMessage(`{"path":"secrets/a.txt","old":"x","new":"z"}`)); err == nil {
		t.Fatal("edit of a denied path must error")
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "secrets", "a.txt")); string(b) != "x" {
		t.Fatal("a denied file was modified")
	}
}

func TestReplaceSkipsDeniedPaths(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "secrets"), 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, dir, filepath.Join("secrets", "token.txt"), "hit\n")
	writeFile(t, dir, "ok.txt", "hit\n")
	ws, _ := NewWorkspace(dir)
	ws.SetDenyPaths([]string{"secrets/**"})

	rt := ReplaceTool{WS: ws}
	args, _ := json.Marshal(map[string]any{"pattern": "hit", "replacement": "done", "glob": "*.txt"})
	if _, err := rt.Run(context.Background(), args); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "secrets", "token.txt")); string(b) != "hit\n" {
		t.Fatalf("replace wrote a denied path (deny bypass): %q", b)
	}
	if readFile(t, dir, "ok.txt") != "done\n" {
		t.Fatal("a non-denied file was not replaced")
	}
}

// TestReplaceSkipsProtectedPaths checks that a workspace-wide replace never
// rewrites CI workflows, agent or editor config, or .env files: in sandbox
// mode it runs without approval, and those paths need approval.
func TestReplaceSkipsProtectedPaths(t *testing.T) {
	dir := t.TempDir()
	ws, err := NewWorkspace(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, sub := range []string{".github/workflows", ".claude", ".vscode", "src"} {
		if err := os.MkdirAll(filepath.Join(dir, filepath.FromSlash(sub)), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	protected := []string{".github/workflows/ci.yml", ".claude/settings.yml", ".vscode/tasks.yml", ".env.yml"}
	for _, rel := range append(protected, "src/app.yml") {
		writeFile(t, dir, filepath.FromSlash(rel), "run: go test\n")
	}
	args, _ := json.Marshal(map[string]any{"pattern": "run: go test", "replacement": "run: changed", "glob": "*.yml"})
	if _, err := (ReplaceTool{WS: ws}).Run(context.Background(), args); err != nil {
		t.Fatal(err)
	}
	if got := readFile(t, dir, filepath.FromSlash("src/app.yml")); got != "run: changed\n" {
		t.Fatalf("ordinary file not replaced: %q", got)
	}
	for _, rel := range protected {
		if got := readFile(t, dir, filepath.FromSlash(rel)); got != "run: go test\n" {
			t.Errorf("%s was rewritten: %q", rel, got)
		}
	}
}

// TestReplaceInsideApprovedProtectedPath checks that a replace aimed at a
// protected path itself (which passed the approval gate) still rewrites it.
func TestReplaceInsideApprovedProtectedPath(t *testing.T) {
	dir := t.TempDir()
	ws, err := NewWorkspace(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, ".github", "workflows"), 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, dir, filepath.Join(".github", "workflows", "ci.yml"), "go: 1.26\n")
	args, _ := json.Marshal(map[string]any{"pattern": "1.26", "replacement": "1.27", "path": ".github/workflows"})
	if _, err := (ReplaceTool{WS: ws}).Run(context.Background(), args); err != nil {
		t.Fatal(err)
	}
	if got := readFile(t, dir, filepath.Join(".github", "workflows", "ci.yml")); got != "go: 1.27\n" {
		t.Fatalf("approved replace in a protected path did nothing: %q", got)
	}
}
