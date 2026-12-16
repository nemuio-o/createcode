package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nemuio-o/createcode/internal/config"
)

func isolateCLIProvider(t *testing.T) {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("CREATECODE_USER_CONFIG", filepath.Join(dir, "config"))
	t.Setenv("CREATECODE_SECRETS", filepath.Join(dir, "secrets.json"))
	for _, name := range []string{"CREATECODE_BASE_URL", "CREATECODE_MODEL", "CREATECODE_API_KEY", "CREATECODE_API_KEYS", "COMMANDCODE_API_KEY"} {
		t.Setenv(name, "")
	}
}

func TestProviderAddAndList(t *testing.T) {
	isolateCLIProvider(t)
	if err := providerAddCmd([]string{"My Local", "http://localhost:11434/v1/chat/completions/", "--no-key"}); err != nil {
		t.Fatal(err)
	}
	customs := config.CustomProviders()
	if len(customs) != 1 {
		t.Fatalf("customs = %+v", customs)
	}
	if customs[0].ID != "my-local" || customs[0].BaseURL != "http://localhost:11434/v1" || customs[0].Protocol != "openai" {
		t.Fatalf("custom = %+v", customs[0])
	}
	if keys, _ := config.KeyPool("custom-my-local"); len(keys) != 0 {
		t.Fatalf("--no-key stored keys: %v", keys)
	}
	if err := providerAddCmd([]string{"My Local", "http://localhost:11435/v1", "--no-key"}); err != nil {
		t.Fatal(err)
	}
	ids := map[string]bool{}
	for _, c := range config.CustomProviders() {
		ids[c.ID] = true
	}
	if !ids["my-local"] || !ids["my-local-2"] {
		t.Fatalf("ids = %v", ids)
	}
	if err := providerAddCmd([]string{"Duplicate", "HTTP://LOCALHOST:11434/v1/", "--no-key"}); err == nil || !strings.Contains(err.Error(), "already listed") {
		t.Fatalf("duplicate err = %v", err)
	}
	if err := providerAddCmd([]string{"Claude Proxy", "https://proxy.example/v1/messages", "--anthropic", "--no-key"}); err != nil {
		t.Fatal(err)
	}
	foundAnthropic := false
	for _, c := range config.CustomProviders() {
		if c.ID == "claude-proxy" {
			foundAnthropic = true
			if c.Protocol != "anthropic" || c.BaseURL != "https://proxy.example" {
				t.Fatalf("anthropic custom = %+v", c)
			}
		}
	}
	if !foundAnthropic {
		t.Fatal("anthropic custom provider missing")
	}
	out := captureStdout(t, func() {
		if err := providerListCmd(); err != nil {
			t.Fatalf("list: %v", err)
		}
	})
	if !strings.Contains(out, "my-local") || !strings.Contains(out, "http://localhost:11434/v1") || !strings.Contains(out, "yes") {
		t.Fatalf("list output = %q", out)
	}
	if strings.Contains(out, "secret") {
		t.Fatalf("list leaked a key: %q", out)
	}
	_ = os.Getenv("CREATECODE_USER_CONFIG")
}

func TestProviderAddUsage(t *testing.T) {
	isolateCLIProvider(t)
	if err := providerAddCmd([]string{"only-name"}); err == nil {
		t.Fatal("missing URL accepted")
	}
	if err := providerAddCmd([]string{"Name", "http://localhost:1/v1", "--bogus"}); err == nil {
		t.Fatal("unknown flag accepted")
	}
}
