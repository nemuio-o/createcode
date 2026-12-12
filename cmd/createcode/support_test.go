package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nemuio-o/createcode/internal/workspacetrust"
)

func TestCollectSupport(t *testing.T) {
	t.Setenv("CREATECODE_DB", filepath.Join(t.TempDir(), "cc.db"))
	t.Setenv("CREATECODE_USER_CONFIG", filepath.Join(t.TempDir(), "none"))
	t.Setenv("CREATECODE_API_KEY", "supersecret123")
	t.Setenv("CREATECODE_BASE_URL", "https://user:pass123@gateway.local/v1?token=query456")
	cwd := t.TempDir()
	workspacetrust.TrustForTest(t, cwd)
	if err := os.MkdirAll(filepath.Join(cwd, ".createcode"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cwd, ".createcode", "config"), []byte("env.MY_TOKEN = envsecret456\ndev.command = KEY=topsecret789 run\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	files, err := collectSupport(cwd)
	if err != nil {
		t.Fatalf("collectSupport: %v", err)
	}
	if len(files) != 5 {
		t.Fatalf("got %d files, want 5", len(files))
	}
	cfg := ""
	for _, f := range files {
		if strings.TrimSpace(f.Content) == "" {
			t.Fatalf("file %s is empty", f.Name)
		}
		for _, secret := range []string{"supersecret123", "pass123", "query456", "envsecret456", "topsecret789"} {
			if strings.Contains(f.Content, secret) {
				t.Fatalf("file %s leaked %q", f.Name, secret)
			}
		}
		if f.Name == "config.txt" {
			cfg = f.Content
		}
	}
	if !strings.Contains(cfg, "api_key: set") {
		t.Fatalf("config.txt missing api_key marker: %q", cfg)
	}
	if !strings.Contains(cfg, "env keys (values omitted)") {
		t.Fatalf("config.txt missing env notice: %q", cfg)
	}
	if !strings.Contains(cfg, "MY_TOKEN") {
		t.Fatalf("config.txt should list env key names: %q", cfg)
	}
	if !strings.Contains(cfg, "dev.command: (set)") {
		t.Fatalf("config.txt should redact dev.command: %q", cfg)
	}
}

func TestSupportBundleCmd(t *testing.T) {
	t.Setenv("CREATECODE_DB", filepath.Join(t.TempDir(), "cc.db"))
	t.Setenv("CREATECODE_USER_CONFIG", filepath.Join(t.TempDir(), "none"))
	t.Setenv("CREATECODE_API_KEY", "supersecret123")
	cwd := t.TempDir()
	out := t.TempDir()

	stdout := captureStdout(t, func() {
		if err := supportBundleCmd([]string{"--cwd", cwd, "--out", out}); err != nil {
			t.Fatalf("supportBundleCmd: %v", err)
		}
	})
	dir := strings.TrimSpace(stdout)
	if !strings.HasPrefix(dir, out) {
		t.Fatalf("bundle dir %q is not under out %q", dir, out)
	}
	if st, err := os.Stat(dir); err != nil || !st.IsDir() {
		t.Fatalf("bundle dir missing: %v", err)
	}
	for _, name := range []string{"README.txt", "config.txt"} {
		b, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			t.Fatalf("read %s: %v", name, err)
		}
		if strings.Contains(string(b), "supersecret123") {
			t.Fatalf("%s contains the API key value", name)
		}
	}

	jsonOut := captureStdout(t, func() {
		if err := supportBundleCmd([]string{"--cwd", cwd, "--out", out, "--json"}); err != nil {
			t.Fatalf("supportBundleCmd --json: %v", err)
		}
	})
	var parsed map[string]any
	if err := json.Unmarshal([]byte(jsonOut), &parsed); err != nil {
		t.Fatalf("json output invalid: %v (%q)", err, jsonOut)
	}
	if _, ok := parsed["dir"]; !ok {
		t.Fatalf("json output missing dir key: %q", jsonOut)
	}
}

func TestSupportBundleCmdErrors(t *testing.T) {
	if err := supportBundleCmd([]string{"--nope"}); err == nil {
		t.Fatal("expected error for unknown flag")
	}
	if err := supportBundleCmd([]string{"--out="}); err == nil {
		t.Fatal("expected error for empty --out")
	}
}
