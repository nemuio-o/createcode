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

func initToolRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	run := func(args ...string) {
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v: %s", args, err, out)
		}
	}
	run("init", "-q")
	run("config", "user.email", "t@e")
	run("config", "user.name", "t")
	return dir
}

func TestSecurityToolFindsSecrets(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "config.env", "AWS_ACCESS_KEY_ID=AKIAABCDEFGHIJKLMNOP\n")
	writeFile(t, dir, "key.pem", "-----BEGIN RSA PRIVATE KEY-----\n")
	writeFile(t, dir, "clean.txt", "hello world, nothing secret here\n")
	ws, err := NewWorkspace(dir)
	if err != nil {
		t.Fatal(err)
	}
	res, err := (SecurityTool{WS: ws}).Run(context.Background(), nil)
	if err != nil {
		t.Fatalf("security: %v", err)
	}
	for _, want := range []string{"config.env:1: aws-access-key", "key.pem:1: private-key"} {
		if !strings.Contains(res.Output, want) {
			t.Fatalf("output = %q, want %q", res.Output, want)
		}
	}
	if strings.Contains(res.Output, "clean.txt") {
		t.Fatalf("clean file reported: %q", res.Output)
	}
	if strings.Contains(res.Output, "AKIAABCDEFGHIJKLMNOP") {
		t.Fatalf("secret value leaked: %q", res.Output)
	}
}

func TestSecurityToolSkipsDeniedAndScopesPath(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, dir, filepath.Join("sub", "s.txt"), "token = abcdefghijklmnopqrstuvwx\n")
	writeFile(t, dir, "top.txt", "password: qwertyuiopasdfghjklzxc\n")
	ws, err := NewWorkspace(dir)
	if err != nil {
		t.Fatal(err)
	}
	res, err := (SecurityTool{WS: ws}).Run(context.Background(), json.RawMessage(`{"path":"sub"}`))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(res.Output, "sub/s.txt") || strings.Contains(res.Output, "top.txt") {
		t.Fatalf("path scope output = %q", res.Output)
	}

	ws.SetDenyPaths([]string{"sub/**"})
	res, err = (SecurityTool{WS: ws}).Run(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(res.Output, "sub/s.txt") {
		t.Fatalf("denied path scanned: %q", res.Output)
	}
	if !strings.Contains(res.Output, "top.txt") {
		t.Fatalf("top.txt should still be reported: %q", res.Output)
	}
}

func TestSecurityToolDiffMode(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not found in PATH")
	}
	dir := initToolRepo(t)
	writeFile(t, dir, "app.go", "package main\n")
	run := func(args ...string) {
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v: %s", args, err, out)
		}
	}
	run("add", "app.go")
	run("commit", "-m", "init")
	if err := os.WriteFile(filepath.Join(dir, "app.go"), []byte("package main\nvar key = \"AKIAABCDEFGHIJKLMNOP\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	ws, err := NewWorkspace(dir)
	if err != nil {
		t.Fatal(err)
	}
	res, err := (SecurityTool{WS: ws}).Run(context.Background(), json.RawMessage(`{"diff":true}`))
	if err != nil {
		t.Fatalf("diff scan: %v", err)
	}
	if !strings.Contains(res.Output, "app.go: aws-access-key") {
		t.Fatalf("diff output = %q, want app.go aws-access-key", res.Output)
	}
	if strings.Contains(res.Output, "AKIAABCDEFGHIJKLMNOP") {
		t.Fatalf("secret leaked in diff output: %q", res.Output)
	}

	run("checkout", "--", "app.go")
	res, err = (SecurityTool{WS: ws}).Run(context.Background(), json.RawMessage(`{"diff":true}`))
	if err != nil {
		t.Fatal(err)
	}
	if res.Output != "no secret patterns in the diff" {
		t.Fatalf("clean diff = %q", res.Output)
	}
}

func TestSecurityToolDiffNotARepo(t *testing.T) {
	ws, err := NewWorkspace(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := (SecurityTool{WS: ws}).Run(context.Background(), json.RawMessage(`{"diff":true}`)); err == nil {
		t.Fatalf("diff scan in non-repo: err = nil, want error")
	}
}

func TestSecurityToolCleanWorkspace(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "a.go", "package main\nfunc main() {}\n")
	ws, err := NewWorkspace(dir)
	if err != nil {
		t.Fatal(err)
	}
	res, err := (SecurityTool{WS: ws}).Run(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if res.Output != "no secret patterns found" {
		t.Fatalf("output = %q, want no findings", res.Output)
	}
}
