package config

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func isolateSecrets(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "secrets.json")
	t.Setenv("CREATECODE_SECRETS", path)
	t.Setenv("CREATECODE_SECRETS_LOG", filepath.Join(dir, "audit", "secrets.log"))
	t.Setenv("CREATECODE_USER_CONFIG", filepath.Join(t.TempDir(), "none.conf"))
	t.Setenv("CREATECODE_API_KEY", "")
	t.Setenv("COMMANDCODE_API_KEY", "")
	t.Setenv("CREATECODE_API_KEYS", "")
	return path
}

func readSecretJSON(t *testing.T, path string) map[string]any {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var decoded map[string]any
	if err := json.Unmarshal(data, &decoded); err != nil {
		t.Fatalf("secrets file is not JSON: %v", err)
	}
	return decoded
}

func TestSecretsAreEncryptedAtRest(t *testing.T) {
	path := isolateSecrets(t)
	const value = "sk-secret-12345678"
	if err := SetSecret(DefaultSecretName, value); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), value) {
		t.Fatalf("plaintext value persisted:\n%s", data)
	}
	decoded := readSecretJSON(t, path)
	if decoded["v"] != float64(secretsFormatVersion) {
		t.Fatalf("version = %v, want %d", decoded["v"], secretsFormatVersion)
	}
	entries, ok := decoded["entries"].(map[string]any)
	if !ok || entries[DefaultSecretName] == nil {
		t.Fatalf("entries = %v", decoded["entries"])
	}
	if got, err := GetSecret(DefaultSecretName); err != nil || got != value {
		t.Fatalf("value = %q err = %v", got, err)
	}
}

func TestSecretsMigrateLegacyPlaintextWithoutBackup(t *testing.T) {
	path := isolateSecrets(t)
	legacy := `{"api_key":"sk-legacy-123456","backup":"legacy-second-9999"}` + "\n"
	if err := os.WriteFile(path, []byte(legacy), 0o600); err != nil {
		t.Fatal(err)
	}
	// A plain read migrates: plaintext must not linger until the next write.
	if got, err := GetSecret("backup"); err != nil || got != "legacy-second-9999" {
		t.Fatalf("legacy value = %q err = %v", got, err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), "sk-legacy-123456") || strings.Contains(string(data), "legacy-second-9999") {
		t.Fatalf("migrated file still holds plaintext:\n%s", data)
	}
	if v := readSecretJSON(t, path)["v"]; v != float64(secretsFormatVersion) {
		t.Fatalf("version after migration = %v", v)
	}
	if matches, _ := filepath.Glob(path + "*.bak"); len(matches) != 0 {
		t.Fatalf("a plaintext backup was written: %v", matches)
	}
	if err := SetSecret("added", "new-value-123456"); err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]string{
		DefaultSecretName: "sk-legacy-123456",
		"backup":          "legacy-second-9999",
		"added":           "new-value-123456",
	} {
		if got, err := GetSecret(name); err != nil || got != want {
			t.Fatalf("%s = %q err = %v, want %q", name, got, err, want)
		}
	}
	audit, err := os.ReadFile(os.Getenv("CREATECODE_SECRETS_LOG"))
	if err != nil {
		t.Fatalf("audit log: %v", err)
	}
	if !strings.Contains(string(audit), `"event":"migrate"`) || !strings.Contains(string(audit), `"event":"encrypt"`) {
		t.Fatalf("audit log missing migration/encryption entries:\n%s", audit)
	}
	if strings.Contains(string(audit), "sk-legacy-123456") {
		t.Fatalf("audit log leaked a value:\n%s", audit)
	}
}

func TestSecretsMigrateV2(t *testing.T) {
	path := isolateSecrets(t)
	blob, err := dpapiProtect([]byte("sk-v2-value-123456"))
	if err != nil {
		t.Fatal(err)
	}
	v2 := `{"v":2,"entries":{"api_key":{"dpapi":"` + base64.StdEncoding.EncodeToString(blob) + `"}}}`
	if err := os.WriteFile(path, []byte(v2), 0o600); err != nil {
		t.Fatal(err)
	}
	if got, err := GetSecret(DefaultSecretName); err != nil || got != "sk-v2-value-123456" {
		t.Fatalf("v2 value = %q err = %v", got, err)
	}
	if v := readSecretJSON(t, path)["v"]; v != float64(secretsFormatVersion) {
		t.Fatalf("version after migration = %v", v)
	}
	_, statErr := os.Stat(path + ".v2.bak")
	if runtime.GOOS == "windows" {
		// v2 on Windows is DPAPI ciphertext: kept once as a recovery copy.
		if statErr != nil {
			t.Fatalf("v2 DPAPI backup missing: %v", statErr)
		}
	} else if statErr == nil {
		t.Fatal("v2 outside Windows is plaintext and must not be backed up")
	}
}

func TestSecretsV2ForeignBlobIsPreservedNotGarbage(t *testing.T) {
	path := isolateSecrets(t)
	foreign := base64.StdEncoding.EncodeToString([]byte{0x01, 0x00, 0x00, 0x00, 0xd0, 0x8c, 0x9d, 0xdf, 0xff})
	v2 := `{"v":2,"entries":{"good":{"dpapi":"` + base64.StdEncoding.EncodeToString(mustProtect(t, "good-value-123456")) + `"},"lost":{"dpapi":"` + foreign + `"}}}`
	if err := os.WriteFile(path, []byte(v2), 0o600); err != nil {
		t.Fatal(err)
	}
	listed, err := ListSecrets()
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range listed {
		if e.Name == "lost" && (!e.Unreadable || e.Value != "") {
			t.Fatalf("foreign blob decoded as a credential: %+v", e)
		}
		if e.Name == "good" && e.Value != "good-value-123456" {
			t.Fatalf("good = %+v", e)
		}
	}
	if !strings.Contains(string(mustRead(t, path)), foreign) {
		t.Fatal("unreadable legacy ciphertext was not preserved by migration")
	}
}

func mustProtect(t *testing.T, value string) []byte {
	t.Helper()
	blob, err := dpapiProtect([]byte(value))
	if err != nil {
		t.Fatal(err)
	}
	return blob
}

func mustRead(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestSecretsUnreadableEntryDoesNotBreakStore(t *testing.T) {
	path := isolateSecrets(t)
	if err := SetSecret("good", "reachable-123456"); err != nil {
		t.Fatal(err)
	}
	if err := SetSecret("lost", "unreachable-123456"); err != nil {
		t.Fatal(err)
	}
	decoded := readSecretJSON(t, path)
	entries := decoded["entries"].(map[string]any)
	lost := entries["lost"].(map[string]any)
	tampered := base64.StdEncoding.EncodeToString([]byte("not an AES-GCM ciphertext at all"))
	lost["ct"] = tampered
	data, err := json.Marshal(decoded)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	store, err := LoadSecrets()
	if err != nil {
		t.Fatalf("load with one unreadable entry = %v", err)
	}
	if store["good"] != "reachable-123456" {
		t.Fatalf("good = %q", store["good"])
	}
	if _, ok := store["lost"]; ok {
		t.Fatal("unreadable entry exposed a value")
	}
	listed, err := ListSecrets()
	if err != nil {
		t.Fatal(err)
	}
	var sawGood, sawLost bool
	for _, entry := range listed {
		switch entry.Name {
		case "good":
			sawGood = entry.Value == "reachable-123456" && !entry.Unreadable
		case "lost":
			sawLost = entry.Unreadable && entry.Value == ""
		}
	}
	if !sawGood || !sawLost {
		t.Fatalf("listed = %+v", listed)
	}
	if err := SetSecret("fresh", "fresh-value-123456"); err != nil {
		t.Fatal(err)
	}
	if got, err := GetSecret("good"); err != nil || got != "reachable-123456" {
		t.Fatalf("good after rewrite = %q err = %v", got, err)
	}
	if !strings.Contains(string(mustRead(t, path)), tampered) {
		t.Fatal("unreadable ciphertext was not preserved")
	}
	audit, err := os.ReadFile(os.Getenv("CREATECODE_SECRETS_LOG"))
	if err != nil {
		t.Fatalf("audit log: %v", err)
	}
	if !strings.Contains(string(audit), `"event":"unreadable"`) {
		t.Fatalf("audit log missing unreadable entry:\n%s", audit)
	}
	if strings.Contains(string(audit), "unreachable-123456") {
		t.Fatalf("audit log leaked a value:\n%s", audit)
	}
}

func TestSecretsEntryCiphertextIsBoundToItsName(t *testing.T) {
	path := isolateSecrets(t)
	if err := SetSecret("openai", "sk-openai-123456"); err != nil {
		t.Fatal(err)
	}
	if err := SetSecret("anthropic", "sk-anthropic-123456"); err != nil {
		t.Fatal(err)
	}
	decoded := readSecretJSON(t, path)
	entries := decoded["entries"].(map[string]any)
	entries["openai"], entries["anthropic"] = entries["anthropic"], entries["openai"]
	data, _ := json.Marshal(decoded)
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	store, err := LoadSecrets()
	if err != nil {
		t.Fatal(err)
	}
	if len(store) != 0 {
		t.Fatalf("swapped ciphertexts decrypted under the wrong name: %v", store)
	}
}

func TestSecretsFreshNonceOnEveryWrite(t *testing.T) {
	path := isolateSecrets(t)
	if err := SetSecret("a", "same-value-123456"); err != nil {
		t.Fatal(err)
	}
	first := readSecretJSON(t, path)["entries"].(map[string]any)["a"].(map[string]any)
	if err := SetSecret("b", "other-value-123456"); err != nil {
		t.Fatal(err)
	}
	second := readSecretJSON(t, path)["entries"].(map[string]any)["a"].(map[string]any)
	if first["nonce"] == second["nonce"] || first["ct"] == second["ct"] {
		t.Fatalf("nonce/ciphertext reused across writes: %v vs %v", first, second)
	}
}

func TestSecretsMasterKeyStaysOutOfSecretsFile(t *testing.T) {
	path := isolateSecrets(t)
	if err := SetSecret(DefaultSecretName, "sk-secret-12345678"); err != nil {
		t.Fatal(err)
	}
	decoded := readSecretJSON(t, path)
	kek := decoded["kek"].(map[string]any)
	if kek["backend"] != kekBackendFile || !validKID(kek["kid"].(string)) {
		t.Fatalf("kek ref = %v (tests must default to the file backend)", kek)
	}
	keyDoc := map[string]any{}
	if err := json.Unmarshal(mustRead(t, filepath.Join(filepath.Dir(path), "secrets.kek")), &keyDoc); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(mustRead(t, path)), keyDoc["key"].(string)) {
		t.Fatal("master key leaked into secrets.json")
	}
	if runtime.GOOS != "windows" {
		info, err := os.Stat(filepath.Join(filepath.Dir(path), "secrets.kek"))
		if err != nil || info.Mode().Perm() != 0o600 {
			t.Fatalf("secrets.kek mode = %v err = %v", info.Mode().Perm(), err)
		}
	}
}

func TestSecretsLockedStoreRefusesWritesAndPreservesData(t *testing.T) {
	path := isolateSecrets(t)
	if err := SetSecret(DefaultSecretName, "sk-secret-12345678"); err != nil {
		t.Fatal(err)
	}
	kekPath := filepath.Join(filepath.Dir(path), "secrets.kek")
	if err := os.Remove(kekPath); err != nil {
		t.Fatal(err)
	}
	kekCache.Range(func(k, _ any) bool { kekCache.Delete(k); return true })
	before := mustRead(t, path)
	store, err := LoadSecrets()
	if err != nil || len(store) != 0 {
		t.Fatalf("locked store = %v err = %v, want empty and no error", store, err)
	}
	st, err := StatusOfSecretStore()
	if err != nil || !st.Locked || st.Unreadable != 1 || st.Backend != kekBackendFile {
		t.Fatalf("status = %+v err = %v", st, err)
	}
	if err := SetSecret("other", "other-value-123456"); err == nil {
		t.Fatal("write to a locked store succeeded")
	}
	if err := RemoveSecret(DefaultSecretName); err == nil {
		t.Fatal("remove from a locked store succeeded")
	}
	if string(mustRead(t, path)) != string(before) {
		t.Fatal("locked store was rewritten")
	}
}

func TestSecretsDEKIsBoundToBackend(t *testing.T) {
	path := isolateSecrets(t)
	if err := SetSecret(DefaultSecretName, "sk-secret-12345678"); err != nil {
		t.Fatal(err)
	}
	decoded := readSecretJSON(t, path)
	kid := decoded["kek"].(map[string]any)["kid"].(string)
	decoded["kek"].(map[string]any)["backend"] = "dpapi-file"
	data, _ := json.Marshal(decoded)
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	// Even if the same key bytes were reachable under the other backend name,
	// the DEK's authenticated data names the original backend.
	if b, err := kekBackendByName("dpapi-file", filepath.Dir(path)); err == nil {
		key, err := (&fileKEKBackend{dir: filepath.Dir(path)}).Load(kid)
		if err != nil {
			t.Fatal(err)
		}
		kekCache.Store(b.Name()+"/"+kid, key)
		defer kekCache.Delete(b.Name() + "/" + kid)
	}
	if store, err := LoadSecrets(); err != nil || len(store) != 0 {
		t.Fatalf("backend-swapped store = %v err = %v", store, err)
	}
}

func TestSecretsConcurrentWritersLoseNothing(t *testing.T) {
	isolateSecrets(t)
	const n = 12
	errs := make(chan error, n)
	for i := 0; i < n; i++ {
		go func(i int) {
			_, err := AddSecretKey("openai", fmt.Sprintf("sk-concurrent-%06d", i))
			errs <- err
		}(i)
	}
	for i := 0; i < n; i++ {
		if err := <-errs; err != nil {
			t.Fatal(err)
		}
	}
	keys, err := KeyPool("openai")
	if err != nil || len(keys) != n {
		t.Fatalf("pool size = %d err = %v, want %d", len(keys), err, n)
	}
}
func TestSecretStoreRoundTrip(t *testing.T) {
	path := isolateSecrets(t)
	if err := SetSecret(DefaultSecretName, "sk-secret-12345678"); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm()&0o077 != 0 {
		t.Fatalf("mode = %v, want owner-only permission bits", info.Mode().Perm())
	}
	if value, err := GetSecret(DefaultSecretName); err != nil || value != "sk-secret-12345678" {
		t.Fatalf("value = %q err = %v", value, err)
	}
	names, err := SecretNames()
	if err != nil || len(names) != 1 || names[0] != DefaultSecretName {
		t.Fatalf("names = %v err = %v", names, err)
	}
	if err := RemoveSecret(DefaultSecretName); err != nil {
		t.Fatal(err)
	}
	if value, err := GetSecret(DefaultSecretName); err != nil || value != "" {
		t.Fatalf("after remove value = %q err = %v", value, err)
	}
	if err := RemoveSecret(DefaultSecretName); err != nil {
		t.Fatalf("removing a missing secret = %v", err)
	}
}

func TestSecretsFileRestrictsWindowsACL(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("icacls is Windows-only")
	}
	path := isolateSecrets(t)
	if err := SetSecret(DefaultSecretName, "sk-123456"); err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command("icacls", path).CombinedOutput()
	if err != nil {
		t.Fatalf("icacls: %v (%s)", err, out)
	}
	if strings.Contains(string(out), "(I)") {
		t.Fatalf("inherited ACL entries remain:\n%s", out)
	}
}

func TestKeyPoolIsBackwardCompatibleWithSingleKey(t *testing.T) {
	path := isolateSecrets(t)
	if err := os.WriteFile(path, []byte(`{"api_key":"legacy-key"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	keys, err := KeyPool(DefaultSecretName)
	if err != nil {
		t.Fatal(err)
	}
	if len(keys) != 1 || keys[0] != "legacy-key" {
		t.Fatalf("keys = %v", keys)
	}
}

func TestKeyPoolAddReplaceRemove(t *testing.T) {
	isolateSecrets(t)
	index, err := AddSecretKey("openai", "key-one")
	if err != nil || index != 1 {
		t.Fatalf("add 1: index=%d err=%v", index, err)
	}
	index, err = AddSecretKey("openai", "key-two")
	if err != nil || index != 2 {
		t.Fatalf("add 2: index=%d err=%v", index, err)
	}
	if value, err := GetSecret("openai#2"); err != nil || value != "key-two" {
		t.Fatalf("stored #2 = %q err=%v", value, err)
	}
	keys, err := KeyPool("openai")
	if err != nil || len(keys) != 2 || keys[0] != "key-one" || keys[1] != "key-two" {
		t.Fatalf("pool = %v err=%v", keys, err)
	}

	index, err = ReplaceSecretKey("openai", "replaced")
	if err != nil || index != 1 {
		t.Fatalf("replace: index=%d err=%v", index, err)
	}
	if keys, _ := KeyPool("openai"); len(keys) != 1 || keys[0] != "replaced" {
		t.Fatalf("pool after replace = %v", keys)
	}
	if _, err := AddSecretKey("other", "keep-me"); err != nil {
		t.Fatal(err)
	}

	if _, err := AddSecretKey("openai", "second"); err != nil {
		t.Fatal(err)
	}
	removed, err := RemoveSecretKeys("openai", 1)
	if err != nil || removed != 1 {
		t.Fatalf("remove index: removed=%d err=%v", removed, err)
	}
	if keys, _ := KeyPool("openai"); len(keys) != 1 || keys[0] != "second" {
		t.Fatalf("pool after index remove = %v", keys)
	}
	removed, err = RemoveSecretKeys("openai", 0)
	if err != nil || removed != 1 {
		t.Fatalf("remove all: removed=%d err=%v", removed, err)
	}
	if keys, _ := KeyPool("openai"); len(keys) != 0 {
		t.Fatalf("pool after remove all = %v", keys)
	}
	if value, _ := GetSecret("other"); value != "keep-me" {
		t.Fatalf("unrelated provider changed: %q", value)
	}
	if _, err := RemoveSecretKeys("openai", 3); err == nil {
		t.Fatal("out-of-range index accepted")
	}
}

func TestSecretKeyGroupsAndMasking(t *testing.T) {
	isolateSecrets(t)
	if _, err := AddSecretKey("openai", "sk-openai-1111"); err != nil {
		t.Fatal(err)
	}
	if _, err := AddSecretKey("openai", "sk-openai-2222"); err != nil {
		t.Fatal(err)
	}
	if _, err := AddSecretKey("deepseek", "sk-deep-3333"); err != nil {
		t.Fatal(err)
	}
	groups, err := SecretKeyGroups()
	if err != nil {
		t.Fatal(err)
	}
	if len(groups) != 2 || groups[0].Provider != "deepseek" || groups[1].Provider != "openai" {
		t.Fatalf("groups = %+v", groups)
	}
	if len(groups[1].Keys) != 2 || MaskSecret(groups[1].Keys[0]) != "****1111" || MaskSecret(groups[1].Keys[1]) != "****2222" {
		t.Fatalf("openai keys = %v", groups[1].Keys)
	}
}

func TestResolveBuildsEnvHeadThenStoredPool(t *testing.T) {
	isolateSecrets(t)
	t.Setenv("CREATECODE_API_KEYS", "")
	if _, err := AddSecretKey(DefaultSecretName, "stored-one"); err != nil {
		t.Fatal(err)
	}
	if _, err := AddSecretKey(DefaultSecretName, "stored-two"); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CREATECODE_API_KEY", "env-head")
	cfg := Resolve()
	if cfg.APIKey != "env-head" {
		t.Fatalf("APIKey = %q", cfg.APIKey)
	}
	if len(cfg.APIKeys) != 3 || cfg.APIKeys[0] != "env-head" || cfg.APIKeys[1] != "stored-one" || cfg.APIKeys[2] != "stored-two" {
		t.Fatalf("APIKeys = %v", cfg.APIKeys)
	}
	if cfg.KeyProvider != DefaultSecretName {
		t.Fatalf("KeyProvider = %q", cfg.KeyProvider)
	}
}

func TestAppendKeyAuditNeverContainsKeyValues(t *testing.T) {
	isolateSecrets(t)
	audit := filepath.Join(t.TempDir(), "audit", "keys.log")
	t.Setenv("CREATECODE_KEY_AUDIT", audit)
	if err := AppendKeyAudit("openai", 2, "429"); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(audit)
	if err != nil {
		t.Fatal(err)
	}
	line := string(data)
	if !strings.Contains(line, "provider=openai index=2 reason=429") {
		t.Fatalf("audit = %q", line)
	}
	if strings.Contains(line, "sk-") {
		t.Fatalf("audit leaked a key: %q", line)
	}
}

func TestResolveFallsBackToStoredSecret(t *testing.T) {
	isolateSecrets(t)
	if err := SetSecret(DefaultSecretName, "stored-key-9999"); err != nil {
		t.Fatal(err)
	}
	if cfg := Resolve(); cfg.APIKey != "stored-key-9999" {
		t.Fatalf("APIKey = %q", cfg.APIKey)
	}
	t.Setenv("CREATECODE_API_KEY", "env-key")
	if cfg := Resolve(); cfg.APIKey != "env-key" {
		t.Fatalf("env should win, APIKey = %q", cfg.APIKey)
	}
}

func TestResolveWithoutSecretFallsBackToEmpty(t *testing.T) {
	isolateSecrets(t)
	if cfg := Resolve(); cfg.APIKey != "" {
		t.Fatalf("APIKey = %q", cfg.APIKey)
	}
}

func TestMaskSecret(t *testing.T) {
	if got := MaskSecret("sk-abcdef123456"); got != "****3456" {
		t.Fatalf("mask = %q", got)
	}
	for _, value := range []string{"", "a", "abcd"} {
		if got := MaskSecret(value); got != "****" {
			t.Fatalf("short mask %q = %q", value, got)
		}
	}
}

func TestSetSecretRejectsInvalidInput(t *testing.T) {
	isolateSecrets(t)
	if err := SetSecret("bad name", "value"); err == nil {
		t.Fatal("invalid name accepted")
	}
	if err := SetSecret(DefaultSecretName, ""); err == nil {
		t.Fatal("empty value accepted")
	}
	if err := SetSecret(DefaultSecretName, "line1\nline2"); err == nil {
		t.Fatal("newline value accepted")
	}
}
