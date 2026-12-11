package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSetUserConfigRejectsSecrets(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config")
	t.Setenv("CREATECODE_USER_CONFIG", path)

	for _, key := range []string{"api_key", "API_KEY", "profile.work.token", "client_secret"} {
		if err := SetUserConfig(key, "value"); err == nil {
			t.Fatalf("SetUserConfig(%q) accepted a secret key", key)
		}
	}
	// Non-secret keys still work.
	for _, key := range []string{"model", "serve.max_concurrency", "budget.tokens", "env.MY_TOKEN"} {
		if err := SetUserConfig(key, "value"); err != nil {
			t.Fatalf("SetUserConfig(%q) = %v, want nil", key, err)
		}
	}
	// Nothing secret was written.
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), "api_key") || strings.Contains(string(data), "client_secret") {
		t.Fatalf("secret key persisted:\n%s", data)
	}
}

func TestSecretConfigKey(t *testing.T) {
	secret := []string{"api_key", "API_KEY", "x.token", "profile.work.secret", "client_secret"}
	notSecret := []string{"model", "budget.tokens", "env.MY_TOKEN", "dev.port", "profile.default.password_hash"}
	for _, k := range secret {
		if !isSecretConfigKey(k) {
			t.Fatalf("%q should be secret", k)
		}
	}
	for _, k := range notSecret {
		if isSecretConfigKey(k) {
			t.Fatalf("%q should not be secret", k)
		}
	}
}
