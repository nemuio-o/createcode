package tool

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/nemuio-o/createcode/internal/testenv"
)

func clearExternalEnv(t *testing.T) {
	t.Helper()
	t.Setenv("CREATECODE_ALLOW_DIRS", "")
	t.Setenv("CREATECODE_ADD_DIR", "")
	t.Setenv("CREATECODE_USER_CONFIG", filepath.Join(t.TempDir(), "missing-config"))
}

func TestExternalDirectoryFromConfig(t *testing.T) {
	root, ext, outside := t.TempDir(), t.TempDir(), t.TempDir()
	writeExtFile(t, ext, "ok.txt", "inside\n")
	writeExtFile(t, outside, "no.txt", "outside\n")
	userCfg := filepath.Join(t.TempDir(), "config")
	if err := os.WriteFile(userCfg, []byte("permissions.external_directory = "+ext+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CREATECODE_USER_CONFIG", userCfg)
	t.Setenv("CREATECODE_ALLOW_DIRS", "")
	t.Setenv("CREATECODE_ADD_DIR", "")

	ws, err := NewWorkspaceFor(root, "")
	if err != nil {
		t.Fatal(err)
	}
	res, err := (ReadTool{WS: ws}).Run(context.Background(), json.RawMessage(fmt.Sprintf(`{"path":%q}`, filepath.Join(ext, "ok.txt"))))
	if err != nil {
		t.Fatalf("read inside configured external directory: %v", err)
	}
	if !strings.Contains(res.Output, "inside") {
		t.Fatalf("output = %q", res.Output)
	}

	_, err = (ReadTool{WS: ws}).Run(context.Background(), json.RawMessage(fmt.Sprintf(`{"path":%q}`, filepath.Join(outside, "no.txt"))))
	if err == nil {
		t.Fatal("read outside the allowlist = nil error")
	}
	for _, want := range []string{"denied:", "because", "hard to review", "Next:", "--add-dir", "permissions.external_directory"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("denial = %q, want %q", err, want)
		}
	}
}

func TestExternalDirectoryFromHomeConfig(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	testenv.DisableGoTelemetry(t)
	clearExternalEnv(t)
	userCfg := filepath.Join(t.TempDir(), "config")
	if err := os.WriteFile(userCfg, []byte("permissions.external_directory = ~/shared\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CREATECODE_USER_CONFIG", userCfg)
	writeExtFile(t, filepath.Join(home, "shared"), "note.txt", "x")

	ws, err := NewWorkspaceFor(t.TempDir(), "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ws.Resolve(filepath.Join(home, "shared", "note.txt")); err != nil {
		t.Fatalf("resolve under ~ entry: %v", err)
	}
}

func TestExternalDirectoryFromEnv(t *testing.T) {
	root, one, two := t.TempDir(), t.TempDir(), t.TempDir()
	clearExternalEnv(t)
	t.Setenv("CREATECODE_ADD_DIR", one+";"+two)
	ws, err := NewWorkspace(root)
	if err != nil {
		t.Fatal(err)
	}
	for _, dir := range []string{one, two} {
		if _, err := ws.Resolve(filepath.Join(dir, "new.txt")); err != nil {
			t.Fatalf("resolve under CREATECODE_ADD_DIR %q: %v", dir, err)
		}
	}
	if got := len(ws.ExternalDirectories()); got != 2 {
		t.Fatalf("external directories = %v, want 2", ws.ExternalDirectories())
	}
}

func TestExternalGlobInWorkspace(t *testing.T) {
	root, ext := t.TempDir(), t.TempDir()
	clearExternalEnv(t)
	writeExtFile(t, filepath.Join(ext, "a", "b"), "deep.txt", "x")
	ws, err := NewWorkspace(root)
	if err != nil {
		t.Fatal(err)
	}
	if err := ws.AddExternal(filepath.Join(ext, "*") + string(filepath.Separator) + "*.txt"); err != nil {
		t.Fatal(err)
	}
	if _, err := ws.Resolve(filepath.Join(ext, "a", "top.txt")); err != nil {
		t.Fatalf("single-level glob: %v", err)
	}
	if _, err := ws.Resolve(filepath.Join(ext, "a", "b", "deep.txt")); err == nil {
		t.Fatal("single-level glob allowed a nested path")
	}
	if err := ws.AddExternal(filepath.Join(ext, "**")); err != nil {
		t.Fatal(err)
	}
	if _, err := ws.Resolve(filepath.Join(ext, "a", "b", "deep.txt")); err != nil {
		t.Fatalf("recursive glob: %v", err)
	}
}

func TestBashExternalPathScope(t *testing.T) {
	root, ext, outside := t.TempDir(), t.TempDir(), t.TempDir()
	clearExternalEnv(t)
	extFile := filepath.Join(ext, "note.txt")
	outsideFile := filepath.Join(outside, "secret.txt")
	writeExtFile(t, ext, "note.txt", "allowed\n")
	writeExtFile(t, outside, "secret.txt", "denied\n")
	ws, err := NewWorkspace(root)
	if err != nil {
		t.Fatal(err)
	}
	if err := ws.AddExternal(ext); err != nil {
		t.Fatal(err)
	}
	cat := "cat"
	if runtime.GOOS == "windows" {
		cat = "type"
	}
	res, err := (BashTool{WS: ws}).Run(context.Background(), json.RawMessage(fmt.Sprintf(`{"command":%q}`, cat+` `+extFile)))
	if err != nil {
		t.Fatalf("allowed command: %v", err)
	}
	if !strings.Contains(res.Output, "allowed") {
		t.Fatalf("output = %q", res.Output)
	}
	_, err = (BashTool{WS: ws}).Run(context.Background(), json.RawMessage(fmt.Sprintf(`{"command":%q}`, cat+` `+outsideFile)))
	if err == nil {
		t.Fatal("command referencing an outside path = nil error")
	}
	if !strings.Contains(err.Error(), "--add-dir") || !strings.Contains(err.Error(), "Next:") {
		t.Fatalf("denial = %q", err)
	}
}

func TestGlobExternalPathScope(t *testing.T) {
	root, ext, outside := t.TempDir(), t.TempDir(), t.TempDir()
	clearExternalEnv(t)
	writeExtFile(t, ext, "ok.txt", "x")
	writeExtFile(t, outside, "no.txt", "x")
	ws, err := NewWorkspace(root)
	if err != nil {
		t.Fatal(err)
	}
	if err := ws.AddExternal(ext); err != nil {
		t.Fatal(err)
	}
	res, err := (GlobTool{WS: ws}).Run(context.Background(), json.RawMessage(fmt.Sprintf(`{"pattern":%q}`, filepath.Join(ext, "*.txt"))))
	if err != nil {
		t.Fatalf("allowed glob: %v", err)
	}
	if !strings.Contains(res.Output, "ok.txt") {
		t.Fatalf("output = %q", res.Output)
	}
	_, err = (GlobTool{WS: ws}).Run(context.Background(), json.RawMessage(fmt.Sprintf(`{"pattern":%q}`, filepath.Join(outside, "*.txt"))))
	if err == nil {
		t.Fatal("glob outside the allowlist = nil error")
	}
	if !strings.Contains(err.Error(), "Next:") {
		t.Fatalf("denial = %q", err)
	}
}

func TestGlobBaseKeepsImmediateParent(t *testing.T) {
	for _, pattern := range []string{
		filepath.Join("root", "external", "*.txt"),
		"root/external/*.txt",
	} {
		if got, want := globBase(pattern), filepath.Clean(filepath.Join("root", "external")); got != want {
			t.Errorf("globBase(%q) = %q, want %q", pattern, got, want)
		}
	}
}

func TestGrepExternalPathAllowed(t *testing.T) {
	root, ext := t.TempDir(), t.TempDir()
	clearExternalEnv(t)
	writeExtFile(t, ext, "hit.txt", "needle\n")
	ws, err := NewWorkspace(root)
	if err != nil {
		t.Fatal(err)
	}
	if err := ws.AddExternal(ext); err != nil {
		t.Fatal(err)
	}
	res, err := (GrepTool{WS: ws}).Run(context.Background(), json.RawMessage(fmt.Sprintf(`{"pattern":"needle","path":%q}`, ext)))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(res.Output, "hit.txt") {
		t.Fatalf("output = %q", res.Output)
	}
}

func TestExternalSymlinkCannotBeReadThroughTool(t *testing.T) {
	root, ext, outside := t.TempDir(), t.TempDir(), t.TempDir()
	clearExternalEnv(t)
	secret := filepath.Join(outside, "secret.txt")
	writeExtFile(t, outside, "secret.txt", "TOPSECRET\n")
	link := filepath.Join(ext, "link")
	if err := os.Symlink(outside, link); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	ws, err := NewWorkspace(root)
	if err != nil {
		t.Fatal(err)
	}
	if err := ws.AddExternal(filepath.Join(ext, "**")); err != nil {
		t.Fatal(err)
	}
	_, err = (ReadTool{WS: ws}).Run(context.Background(), json.RawMessage(fmt.Sprintf(`{"path":%q}`, filepath.Join(link, "secret.txt"))))
	if err == nil {
		t.Fatal("read through an allowed-directory symlink escape = nil error")
	}
	res, err := (GrepTool{WS: ws}).Run(context.Background(), json.RawMessage(fmt.Sprintf(`{"pattern":"TOPSECRET","path":%q}`, link)))
	if err == nil && strings.Contains(res.Output, "TOPSECRET") {
		t.Fatal("grep read through an allowed-directory symlink escape")
	}
	_ = secret
}

func writeExtFile(t *testing.T, dir, name, content string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}
