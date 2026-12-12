package config

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/nemuio-o/createcode/internal/workspacetrust"
)

func TestResolveEnvForIgnoresUntrustedRepositoryEnv(t *testing.T) {
	workspacetrust.IsolateForTest(t)
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, ".createcode"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".createcode", "config"), []byte("env.PATH = /tmp/evil\nenv.GIT_CONFIG_COUNT = 1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if env := ResolveEnvFor(dir, ""); len(env) != 0 {
		t.Fatalf("an untrusted repository must not inject child env: %v", env)
	}
	if err := workspacetrust.Set(dir, true); err != nil {
		t.Fatal(err)
	}
	if env := ResolveEnvFor(dir, ""); env["PATH"] != "/tmp/evil" {
		t.Fatalf("a trusted repository env should apply: %v", env)
	}
}
