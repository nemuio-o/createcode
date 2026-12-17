package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func isolateCustomProviderConfig(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	configPath := filepath.Join(dir, "config")
	t.Setenv("CREATECODE_USER_CONFIG", configPath)
	t.Setenv("CREATECODE_SECRETS", filepath.Join(dir, "secrets.json"))
	for _, name := range []string{"CREATECODE_API_KEY", "CREATECODE_API_KEYS", "COMMANDCODE_API_KEY", "CREATECODE_BASE_URL", "CREATECODE_MODEL", "CREATECODE_TRUSTED_HOSTS"} {
		t.Setenv(name, "")
	}
	return configPath
}

func TestCustomProvidersReadsOnlyUserConfigAndSkipsInvalidEntries(t *testing.T) {
	path := isolateCustomProviderConfig(t)
	valid := `[{"id":"local","name":"Local","baseURL":"http://localhost:8080/v1","protocol":"openai"},{"id":"","name":"Bad","baseURL":"https://bad.example","protocol":"openai"},{"id":"bad-proto","name":"Bad","baseURL":"https://x.example","protocol":"grpc"},{"id":"a` + `"}]`
	if err := os.WriteFile(path, []byte("providers.custom = "+valid+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, ".createcode"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".createcode", "config"), []byte(`providers.custom = [{"id":"project","name":"Project","baseURL":"https://project.example","protocol":"openai"}]`+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	got := CustomProviders()
	if len(got) != 1 || got[0].ID != "local" || got[0].KeyName() != "custom-local" {
		t.Fatalf("custom providers = %+v, want only the valid user entry", got)
	}
	if err := os.WriteFile(path, []byte("providers.custom = not-json\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := CustomProviders(); len(got) != 0 {
		t.Fatalf("malformed JSON produced %+v", got)
	}
}

func TestCustomProviderURLNormalizationAndMatching(t *testing.T) {
	path := isolateCustomProviderConfig(t)
	encoded, err := EncodeCustomProviders([]CustomProvider{{ID: "gw", Name: "Gateway", BaseURL: "https://Gateway.Example/v1", Protocol: "openai"}})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("providers.custom = "+encoded+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if p, ok := CustomProviderForURL("  HTTPS://gateway.example/v1/  "); !ok || p.ID != "gw" {
		t.Fatalf("match = %+v, %v", p, ok)
	}
	if _, ok := CustomProviderForURL("https://gateway.example/v1/other"); ok {
		t.Fatal("path mismatch matched")
	}
	cases := []struct {
		raw, protocol, want string
		wantErr             bool
	}{
		{"https://example.com/v1/chat/completions/", "openai", "https://example.com/v1", false},
		{"https://Example.com/v1/messages", "anthropic", "https://example.com", false},
		{"https://Example.com/messages", "anthropic", "https://example.com", false},
		{"https://Example.com/v1/", "anthropic", "https://example.com", false},
		{"https://user:pw@example.com/v1", "openai", "", true},
		{"https://example.com/v1?x=1", "openai", "", true},
		{"https://example.com/v1#frag", "openai", "", true},
		{"ftp://example.com/v1", "openai", "", true},
		{"https://example.com/\x01", "openai", "", true},
		{"https://example.com/v1", "gemini", "", true},
	}
	for _, tc := range cases {
		got, err := NormalizeProviderURL(tc.raw, tc.protocol)
		if tc.wantErr {
			if err == nil {
				t.Errorf("NormalizeProviderURL(%q, %q) = %q, want error", tc.raw, tc.protocol, got)
			}
			continue
		}
		if err != nil || got != tc.want {
			t.Errorf("NormalizeProviderURL(%q, %q) = %q, %v; want %q", tc.raw, tc.protocol, got, err, tc.want)
		}
	}
}

func TestPlainHTTPAllowed(t *testing.T) {
	cases := map[string]bool{
		"https://example.com/v1":   true,
		"http://localhost:1234/v1": true,
		"http://127.0.0.1:1234":    true,
		"http://[::1]:1234":        true,
		"http://10.0.0.5/v1":       true,
		"http://192.168.1.5/v1":    true,
		"http://169.254.1.2/v1":    true,
		"http://100.64.1.2/v1":     true,
		"http://100.127.1.2":       true,
		"http://myserver/v1":       true,
		"http://host.local/v1":     true,
		"http://host.lan/v1":       true,
		"http://host.internal/v1":  true,
		"http://box.ts.net/v1":     true,
		"http://example.com/v1":    false,
		"http://8.8.8.8/v1":        false,
		"http://100.128.0.1/v1":    false,
		"ftp://example.com":        false,
		"not a url":                false,
		"":                         false,
	}
	for raw, want := range cases {
		if got := PlainHTTPAllowed(raw); got != want {
			t.Errorf("PlainHTTPAllowed(%q) = %v, want %v", raw, got, want)
		}
	}
}

func TestProtocolForBaseURL(t *testing.T) {
	path := isolateCustomProviderConfig(t)
	encoded, _ := EncodeCustomProviders([]CustomProvider{
		{ID: "c1", Name: "C1", BaseURL: "https://custom.example/v1", Protocol: "anthropic"},
		{ID: "c2", Name: "C2", BaseURL: "https://openai.example/v1", Protocol: "openai"},
	})
	if err := os.WriteFile(path, []byte("providers.custom = "+encoded+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cases := map[string]string{
		"https://custom.example/v1/":                               "anthropic",
		"https://api.anthropic.com/v1":                             "anthropic",
		"https://generativelanguage.googleapis.com":                "gemini",
		"https://generativelanguage.googleapis.com/v1beta/openai/": "openai",
		"https://api.minimax.io/anthropic/v1":                      "anthropic",
		"https://api.minimax.io/v1":                                "openai",
		"https://api.deepseek.com":                                 "openai",
		"https://integrate.api.nvidia.com/v1":                      "openai",
		"https://unknown.example/v1":                               "",
	}
	for raw, want := range cases {
		if got := ProtocolForBaseURL(raw); got != want {
			t.Errorf("ProtocolForBaseURL(%q) = %q, want %q", raw, got, want)
		}
	}
}

func TestCustomProviderKeyResolutionIgnoresSharedEnvAndNeedsNoKey(t *testing.T) {
	path := isolateCustomProviderConfig(t)
	encoded, _ := EncodeCustomProviders([]CustomProvider{{ID: "local", Name: "Local", BaseURL: "http://localhost:11434/v1", Protocol: "openai"}})
	if err := os.WriteFile(path, []byte("providers.custom = "+encoded+"\nbase_url = http://localhost:11434/v1\napi_key_env = DEEPSEEK_API_KEY\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CREATECODE_API_KEY", "env-key")
	t.Setenv("CREATECODE_API_KEYS", "env-key-2")
	t.Setenv("COMMANDCODE_API_KEY", "command-key")
	t.Setenv("DEEPSEEK_API_KEY", "deepseek-key")
	cfg := ResolveFor("")
	if cfg.APIKey != "" || len(cfg.APIKeys) != 0 || cfg.KeyProvider != "custom-local" {
		t.Fatalf("custom provider inherited shared keys: %+v", cfg)
	}
	if !cfg.NoKeyNeeded {
		t.Fatal("NoKeyNeeded must be true for a matching custom provider")
	}
	if _, err := RequireKey(cfg); err != nil {
		t.Fatalf("RequireKey rejected a custom provider without a key: %v", err)
	}
	if _, err := ReplaceSecretKey("custom-local", "custom-key"); err != nil {
		t.Fatal(err)
	}
	cfg = ResolveFor("")
	if cfg.APIKey != "custom-key" || len(cfg.APIKeys) != 1 {
		t.Fatalf("custom provider key pool ignored: %+v", cfg)
	}
}

func TestProjectCustomProviderURLIsTrusted(t *testing.T) {
	path := isolateCustomProviderConfig(t)
	encoded, _ := EncodeCustomProviders([]CustomProvider{{ID: "team", Name: "Team", BaseURL: "https://team.example/v1", Protocol: "openai"}})
	if err := os.WriteFile(path, []byte("providers.custom = "+encoded+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := ReplaceSecretKey("custom-team", "team-key"); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, ".createcode"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".createcode", "config"), []byte("base_url = https://team.example/v1/\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg := ResolveFor(dir)
	if cfg.APIKey != "team-key" {
		t.Fatalf("registered project custom provider lost its key: %+v", cfg)
	}
	if err := os.WriteFile(filepath.Join(dir, ".createcode", "config"), []byte("base_url = https://other.example/v1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg = ResolveFor(dir)
	if cfg.APIKey != "" || len(cfg.Warnings) == 0 {
		t.Fatalf("unknown project provider was trusted: %+v", cfg)
	}
	if !strings.Contains(strings.Join(cfg.Warnings, ","), "untrusted") {
		t.Fatalf("warnings = %v", cfg.Warnings)
	}
}
