package config

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAddSecretKeyNeverOverwritesUnreadableEntry(t *testing.T) {
	path := isolateSecrets(t)
	if err := SetSecret("openai", "sk-original-123456"); err != nil {
		t.Fatal(err)
	}
	decoded := readSecretJSON(t, path)
	entry := decoded["entries"].(map[string]any)["openai"].(map[string]any)
	entry["ct"] = "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA" // unreadable here
	data, _ := jsonMarshal(decoded)
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	index, err := AddSecretKey("openai", "sk-added-123456")
	if err != nil {
		t.Fatal(err)
	}
	if index != 2 {
		t.Fatalf("index = %d, want 2 (slot 1 holds an unreadable key)", index)
	}
	after := readSecretJSON(t, path)["entries"].(map[string]any)
	if after["openai"].(map[string]any)["ct"] != "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA" {
		t.Fatal("unreadable entry was overwritten")
	}
}

func TestV2PlaintextWithTabStaysReadable(t *testing.T) {
	if isWindows() {
		t.Skip("v2 is DPAPI on Windows")
	}
	path := isolateSecrets(t)
	v2 := `{"v":2,"entries":{"tabbed":{"dpapi":"` + b64("tok\ten-123456") + `"}}}`
	if err := os.WriteFile(path, []byte(v2), 0o600); err != nil {
		t.Fatal(err)
	}
	if got, err := GetSecret("tabbed"); err != nil || got != "tok\ten-123456" {
		t.Fatalf("tabbed = %q err = %v", got, err)
	}
}

func TestMigrationRemovesOldPlaintextBackup(t *testing.T) {
	path := isolateSecrets(t)
	if err := os.WriteFile(path+".bak", []byte(`{"api_key":"sk-old-plaintext-1234"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(`{"api_key":"sk-current-123456"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := GetSecret(DefaultSecretName); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path + ".bak"); !os.IsNotExist(err) {
		t.Fatalf("plaintext backup still present: %v", err)
	}
	other := filepath.Join(filepath.Dir(path), "notes.bak")
	if err := os.WriteFile(other, []byte("not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	removePlaintextBackup(other)
	if _, err := os.Stat(other); err != nil {
		t.Fatal("a non-plaintext-store file was removed")
	}
}

type failingLoadBackend struct{ calls int }

func (*failingLoadBackend) Name() string     { return "secret-service" }
func (*failingLoadBackend) Available() error { return nil }
func (b *failingLoadBackend) Load(string) ([]byte, error) {
	b.calls++
	return nil, errors.New("keyring prompt timed out")
}
func (*failingLoadBackend) Store(string, []byte) error { return nil }
func (*failingLoadBackend) Delete(string) error        { return nil }

func TestKEKBackendFailureIsCachedBriefly(t *testing.T) {
	b := &failingLoadBackend{}
	kid := strings.Repeat("ab", 16)
	t.Cleanup(func() { kekFailures.Delete(b.Name() + "/" + kid) })
	for i := 0; i < 3; i++ {
		if _, err := loadKEK(b, kid); err == nil {
			t.Fatal("failure not returned")
		}
	}
	if b.calls != 1 {
		t.Fatalf("backend called %d times, want 1 within the failure TTL", b.calls)
	}
}
