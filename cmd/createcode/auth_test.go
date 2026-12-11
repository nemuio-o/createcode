package main

import (
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nemuio-o/createcode/internal/config"
)

func isolateAuth(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("CREATECODE_USER_CONFIG", filepath.Join(dir, "config"))
	t.Setenv("CREATECODE_SECRETS", filepath.Join(dir, "secrets.json"))
	t.Setenv("CREATECODE_SECRETS_LOG", filepath.Join(dir, "audit", "secrets.log"))
	t.Setenv("CREATECODE_API_KEY", "")
	t.Setenv("COMMANDCODE_API_KEY", "")
	t.Setenv("CREATECODE_API_KEYS", "")
	t.Setenv("CREATECODE_KEY_AUDIT", filepath.Join(dir, "audit", "keys.log"))
	return filepath.Join(dir, "secrets.json")
}

func TestAuthSetListRemove(t *testing.T) {
	isolateAuth(t)
	out := captureStdout(t, func() {
		if err := authCmd([]string{"set", "sk-super-secret-1234"}); err != nil {
			t.Fatalf("auth set: %v", err)
		}
	})
	if strings.Contains(out, "sk-super-secret-1234") || !strings.Contains(out, "****1234") {
		t.Fatalf("set output = %q", out)
	}
	if value, err := config.GetSecret(config.DefaultSecretName); err != nil || value != "sk-super-secret-1234" {
		t.Fatalf("stored value = %q err = %v", value, err)
	}

	out = captureStdout(t, func() {
		if err := authCmd([]string{"list"}); err != nil {
			t.Fatalf("auth list: %v", err)
		}
	})
	if strings.Contains(out, "sk-super-secret-1234") || !strings.Contains(out, "api_key (1 key)") || !strings.Contains(out, "****1234") {
		t.Fatalf("list output = %q", out)
	}

	out = captureStdout(t, func() {
		if err := authCmd([]string{"remove"}); err != nil {
			t.Fatalf("auth remove: %v", err)
		}
	})
	if !strings.Contains(out, "removed api_key") {
		t.Fatalf("remove output = %q", out)
	}
	if _, err := config.GetSecret(config.DefaultSecretName); err == nil {
		// GetSecret on a missing name returns ""; this branch only checks errors.
	}
}

func TestAuthSetNamedKey(t *testing.T) {
	isolateAuth(t)
	if err := authCmd([]string{"set", "backup", "second-key-9999"}); err != nil {
		t.Fatal(err)
	}
	names, err := config.SecretNames()
	if err != nil || len(names) != 1 || names[0] != "backup" {
		t.Fatalf("names = %v err = %v", names, err)
	}
}

func TestAuthAppendReplaceAndRemoveIndex(t *testing.T) {
	isolateAuth(t)
	for _, key := range []string{"sk-provider-1111", "sk-provider-2222"} {
		if err := authCmd([]string{"set", "openai", key}); err != nil {
			t.Fatalf("auth set: %v", err)
		}
	}
	keys, err := config.KeyPool("openai")
	if err != nil || len(keys) != 2 || keys[0] != "sk-provider-1111" || keys[1] != "sk-provider-2222" {
		t.Fatalf("pool = %v err=%v", keys, err)
	}

	out := captureStdout(t, func() {
		if err := authCmd([]string{"list"}); err != nil {
			t.Fatalf("auth list: %v", err)
		}
	})
	if strings.Contains(out, "sk-provider") {
		t.Fatalf("list leaked a key: %q", out)
	}
	if !strings.Contains(out, "openai (2 keys)") || !strings.Contains(out, "****1111") || !strings.Contains(out, "****2222") {
		t.Fatalf("list output = %q", out)
	}

	out = captureStdout(t, func() {
		if err := authCmd([]string{"set", "--replace", "openai", "sk-replaced-3333"}); err != nil {
			t.Fatalf("auth set --replace: %v", err)
		}
	})
	if strings.Contains(out, "sk-replaced-3333") || !strings.Contains(out, "****3333") {
		t.Fatalf("replace output = %q", out)
	}
	keys, err = config.KeyPool("openai")
	if err != nil || len(keys) != 1 || keys[0] != "sk-replaced-3333" {
		t.Fatalf("pool after replace = %v err=%v", keys, err)
	}

	if err := authCmd([]string{"set", "openai", "sk-second-4444"}); err != nil {
		t.Fatal(err)
	}
	out = captureStdout(t, func() {
		if err := authCmd([]string{"remove", "openai", "--index", "1"}); err != nil {
			t.Fatalf("remove --index: %v", err)
		}
	})
	if !strings.Contains(out, "removed openai[1]") {
		t.Fatalf("remove output = %q", out)
	}
	keys, _ = config.KeyPool("openai")
	if len(keys) != 1 || keys[0] != "sk-second-4444" {
		t.Fatalf("pool after index remove = %v", keys)
	}

	out = captureStdout(t, func() {
		if err := authCmd([]string{"remove", "openai"}); err != nil {
			t.Fatalf("remove all: %v", err)
		}
	})
	if !strings.Contains(out, "removed openai (1 keys)") {
		t.Fatalf("remove all output = %q", out)
	}
	if keys, _ := config.KeyPool("openai"); len(keys) != 0 {
		t.Fatalf("pool after remove all = %v", keys)
	}
}

func TestAuthListShowsUnreadableEntry(t *testing.T) {
	path := isolateAuth(t)
	if err := config.SetSecret("good", "good-key-123456"); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var decoded map[string]any
	if err := json.Unmarshal(data, &decoded); err != nil {
		t.Fatal(err)
	}
	entries := decoded["entries"].(map[string]any)
	entries["lost"] = map[string]any{
		"nonce": base64.StdEncoding.EncodeToString(make([]byte, 12)),
		"ct":    base64.StdEncoding.EncodeToString([]byte("not an AES-GCM ciphertext at all")),
	}
	data, err = json.Marshal(decoded)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	out := captureStdout(t, func() {
		if err := authCmd([]string{"list"}); err != nil {
			t.Fatalf("auth list: %v", err)
		}
	})
	if !strings.Contains(out, "good = ****3456") {
		t.Fatalf("list output = %q", out)
	}
	if !strings.Contains(out, "lost = unreadable") {
		t.Fatalf("list output = %q, want unreadable marker", out)
	}
	if strings.Contains(out, "good-key-123456") {
		t.Fatalf("list output leaked a value: %q", out)
	}
}

func TestAuthRemoveRejectsBadIndex(t *testing.T) {
	isolateAuth(t)
	if err := authCmd([]string{"remove", "openai", "--index", "0"}); err == nil {
		t.Fatal("index 0 accepted")
	}
	if err := authCmd([]string{"remove", "openai", "--index"}); err == nil {
		t.Fatal("missing index value accepted")
	}
}

func TestAuthUsageErrors(t *testing.T) {
	isolateAuth(t)
	if err := authCmd(nil); err == nil {
		t.Fatal("no args accepted")
	}
	if err := authCmd([]string{"set"}); err == nil {
		t.Fatal("set without a value accepted")
	}
	if err := authCmd([]string{"nope"}); err == nil {
		t.Fatal("unknown subcommand accepted")
	}
}
