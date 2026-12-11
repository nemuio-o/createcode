package config

import (
	"errors"
	"testing"
)

// refusingKEKBackend probes as available but refuses every write, like a
// locked keychain or a dismissed keyring prompt.
type refusingKEKBackend struct{ deleted int }

func (*refusingKEKBackend) Name() string                { return kekBackendKeychain }
func (*refusingKEKBackend) Available() error            { return nil }
func (*refusingKEKBackend) Load(string) ([]byte, error) { return nil, errKEKNotFound }
func (*refusingKEKBackend) Store(string, []byte) error {
	return errors.New("user denied keychain access")
}
func (b *refusingKEKBackend) Delete(string) error { b.deleted++; return nil }

func TestSecretsFallBackWhenOSBackendRefusesWrite(t *testing.T) {
	path := isolateSecrets(t)
	refusing := &refusingKEKBackend{}
	prev := kekCandidates
	kekCandidates = func(dir string) ([]kekBackend, error) {
		return []kekBackend{refusing, &fileKEKBackend{dir: dir}}, nil
	}
	t.Cleanup(func() { kekCandidates = prev })
	if err := SetSecret(DefaultSecretName, "sk-fallback-123456"); err != nil {
		t.Fatalf("save failed instead of falling back: %v", err)
	}
	if got := readSecretJSON(t, path)["kek"].(map[string]any)["backend"]; got != kekBackendFile {
		t.Fatalf("backend = %v, want file fallback", got)
	}
	if got, err := GetSecret(DefaultSecretName); err != nil || got != "sk-fallback-123456" {
		t.Fatalf("value = %q err = %v", got, err)
	}
}

func TestSecretsExplicitBackendNeverFallsBack(t *testing.T) {
	isolateSecrets(t)
	t.Setenv("CREATECODE_SECRETS_BACKEND", "no-such-backend")
	if err := SetSecret(DefaultSecretName, "sk-explicit-123456"); err == nil {
		t.Fatal("unknown explicit backend was silently replaced")
	}
}
