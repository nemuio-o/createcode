package config

import (
	"path/filepath"
	"testing"
)

func TestNewerProvidersNeverReceiveAnotherProvidersKey(t *testing.T) {
	t.Setenv("CREATECODE_USER_CONFIG", filepath.Join(t.TempDir(), "config"))
	t.Setenv("CREATECODE_SECRETS", filepath.Join(t.TempDir(), "secrets.json"))
	for _, name := range []string{"CREATECODE_API_KEY", "CREATECODE_API_KEYS"} {
		t.Setenv(name, "")
	}
	t.Setenv("COMMANDCODE_API_KEY", "environment-key")
	if _, err := ReplaceSecretKey(DefaultSecretName, "default-key"); err != nil {
		t.Fatal(err)
	}
	for host, name := range keyHosts {
		if !ownKeyOnly(name) {
			continue
		}
		if key, _, _, _ := resolveAPIKey(true, "https://"+host+"/v1", ""); key != "" {
			t.Errorf("%s would receive another provider's key", host)
		}
		if _, err := ReplaceSecretKey(name, name+"-key"); err != nil {
			t.Fatal(err)
		}
		if key, _, provider, _ := resolveAPIKey(true, "https://"+host+"/v1", ""); key != name+"-key" || provider != name {
			t.Errorf("%s: wrong key or provider %q", host, provider)
		}
	}
}
