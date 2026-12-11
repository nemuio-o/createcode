package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestServeTokenEnvOnly(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("CREATECODE_USER_CONFIG", filepath.Join(dir, "none.conf"))
	if err := os.MkdirAll(filepath.Join(dir, ".createcode"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".createcode", "config"), []byte("serve.token = from-file\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	// A token in the file is ignored; the env var is the only source.
	if got := ResolveProfileFor(dir, "").ServeToken; got != "" {
		t.Fatalf("ServeToken = %q, want empty (file must be ignored)", got)
	}
	t.Setenv("CREATECODE_SERVE_TOKEN", "s3cret")
	if got := ResolveProfileFor(dir, "").ServeToken; got != "s3cret" {
		t.Fatalf("ServeToken = %q, want s3cret", got)
	}
}

func TestServeAuthEnabled(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("CREATECODE_USER_CONFIG", filepath.Join(dir, "none.conf"))
	t.Setenv("CREATECODE_SERVE_TOKEN", "")
	t.Setenv("CREATECODE_SERVE_AUTH", "")

	if ResolveProfileFor(dir, "").AuthEnabled() {
		t.Fatal("auth should be disabled by default")
	}
	t.Setenv("CREATECODE_SERVE_AUTH", "true")
	if !ResolveProfileFor(dir, "").AuthEnabled() {
		t.Fatal("serve.auth=true should enable auth")
	}
	t.Setenv("CREATECODE_SERVE_AUTH", "")
	t.Setenv("CREATECODE_SERVE_TOKEN", "tok")
	if !ResolveProfileFor(dir, "").AuthEnabled() {
		t.Fatal("a configured token should enable auth")
	}
}

func TestTokenMatches(t *testing.T) {
	c := Config{ServeToken: "abc"}
	if !c.TokenMatches("abc") {
		t.Fatal("matching token rejected")
	}
	if c.TokenMatches("abd") || c.TokenMatches("") || c.TokenMatches("abcd") {
		t.Fatal("non-matching token accepted")
	}
	if (Config{}).TokenMatches("") {
		t.Fatal("empty configured token must never match")
	}
}
