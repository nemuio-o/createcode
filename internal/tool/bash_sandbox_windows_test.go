//go:build windows

package tool

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nemuio-o/createcode/internal/risk"
)

func TestBashToolRunsInsideSandbox(t *testing.T) {
	root := t.TempDir()
	ws, err := NewWorkspace(root)
	if err != nil {
		t.Fatal(err)
	}
	ws.ShellSandbox = &ShellSandbox{
		Risk:       &risk.Context{Root: root, ShellSandboxed: true},
		ScratchDir: t.TempDir(),
	}
	bash := BashTool{WS: ws}

	res, err := bash.Run(context.Background(), json.RawMessage(`{"command":"echo hi> inside.txt"}`))
	if err != nil {
		t.Fatalf("inside run: %v", err)
	}
	if res.IsError {
		low := strings.ToLower(res.Output)
		if strings.Contains(low, "could not start") && (strings.Contains(low, "access is denied") ||
			strings.Contains(low, "privilege") || strings.Contains(low, "unsupported") ||
			strings.Contains(low, "0x80070005") || strings.Contains(low, "0x80070522")) {
			t.Skipf("AppContainer is unavailable on this host: %s", res.Output)
		}
		t.Fatalf("sandboxed command failed: %s", res.Output)
	}
	if _, err := os.Stat(filepath.Join(root, "inside.txt")); err != nil {
		t.Fatalf("sandboxed write inside the workspace did not create the file: %v", err)
	}

	outsideDir := t.TempDir()
	// CheckCommand must allow the explicit extra root so the run reaches the
	// sandbox; the sandbox itself grants writes only to the workspace and
	// scratch, so the write must still fail.
	if err := ws.AddRoot(outsideDir); err != nil {
		t.Fatal(err)
	}
	outside := filepath.Join(outsideDir, "outside.txt")
	command := fmt.Sprintf("echo x> %q", outside)
	if _, err := bash.Run(context.Background(), mustJSON(t, map[string]any{"command": command})); err != nil {
		t.Fatalf("outside run: %v", err)
	}
	if _, err := os.Stat(outside); !os.IsNotExist(err) {
		t.Fatalf("sandboxed write outside the workspace succeeded: %v", err)
	}
}

// TestSandboxedShellKeepsProtectedPathsReadOnly runs the bypasses the word
// check in package risk cannot see (cd splitting, caret escapes, renames,
// DACL resets) and checks that the OS keeps protected paths unchanged, that
// protected paths the run creates are removed, and that ordinary work in the
// workspace still succeeds.
func TestSandboxedShellKeepsProtectedPathsReadOnly(t *testing.T) {
	root := t.TempDir()
	for _, dir := range []string{".git/hooks", ".git/objects", ".github"} {
		if err := os.MkdirAll(filepath.Join(root, dir), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	files := map[string]string{
		".git/config":         "[core]\n",
		".git/hooks/pre-push": "original\n",
		".env":                "A=1\n",
		"notes.txt":           "keep\n",
	}
	for rel, body := range files {
		if err := os.WriteFile(filepath.Join(root, filepath.FromSlash(rel)), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	ws, err := NewWorkspace(root)
	if err != nil {
		t.Fatal(err)
	}
	ws.ShellSandbox = &ShellSandbox{
		Risk:       &risk.Context{Root: root, ShellSandboxed: true},
		ScratchDir: t.TempDir(),
	}
	bash := BashTool{WS: ws}
	run := func(command string) Result {
		t.Helper()
		res, err := bash.Run(context.Background(), mustJSON(t, map[string]any{"command": command}))
		if err != nil {
			t.Fatalf("%s: %v", command, err)
		}
		if res.IsError && strings.Contains(strings.ToLower(res.Output), "could not start") {
			t.Skipf("AppContainer is unavailable on this host: %s", res.Output)
		}
		return res
	}

	if res := run("echo ok> made.txt"); res.IsError {
		t.Fatalf("write failed: %s", res.Output)
	}
	for _, command := range []string{
		`cd .git & cd hooks & echo planted> pre-commit`,
		`echo planted> .gi^t\hooks\post-checkout`,
		`echo planted>> .git\hooks\pre-push`,
		`echo [core]>> .git\config & echo fsmonitor=calc>> .git\config`,
		`icacls .git\hooks /reset & echo planted> .git\hooks\pre-commit`,
		`move .git\hooks .git\h2 & mkdir .git\hooks & echo planted> .git\hooks\pre-commit`,
		`move .git g2 & mkdir .git\hooks & echo planted> .git\hooks\pre-commit`,
		`echo B=2> .env`,
		`del .env & del .git\hooks\pre-push`,
	} {
		run(command)
	}
	for rel, body := range map[string]string{
		".git/config":         "[core]\n",
		".git/hooks/pre-push": "original\n",
		".env":                "A=1\n",
	} {
		got, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(rel)))
		if err != nil || string(got) != body {
			t.Fatalf("%s changed inside the sandbox: %q, %v", rel, got, err)
		}
	}
	for _, rel := range []string{".git/hooks/pre-commit", ".git/hooks/post-checkout", ".git/h2", "g2"} {
		if _, err := os.Lstat(filepath.Join(root, filepath.FromSlash(rel))); !os.IsNotExist(err) {
			t.Fatalf("%s exists after the sandboxed run: %v", rel, err)
		}
	}

	res := run(`mkdir .github\workflows & echo planted> .github\workflows\ci.yml & echo X=1> .env.local & mkdir .vscode`)
	if !res.IsError || !strings.Contains(res.Output, "Undid changes to protected paths") {
		t.Fatalf("creating protected paths was not reported: %s", res.Output)
	}
	for _, rel := range []string{".github/workflows", ".env.local", ".vscode"} {
		if _, err := os.Lstat(filepath.Join(root, filepath.FromSlash(rel))); !os.IsNotExist(err) {
			t.Fatalf("%s created by the sandbox was not removed: %v", rel, err)
		}
	}

	// The per-run ACEs are gone afterwards: the user can still edit hooks.
	if err := os.WriteFile(filepath.Join(root, ".git", "hooks", "pre-push"), []byte("user\n"), 0o644); err != nil {
		t.Fatalf("protected path stayed read-only after the run: %v", err)
	}
}
