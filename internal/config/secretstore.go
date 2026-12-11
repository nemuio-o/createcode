package config

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"unicode/utf8"
)

// On-disk format of secrets.json.
//
//	v1  {"name": "plaintext"}                                  (legacy, migrated)
//	v2  {"v":2,"entries":{"name":{"dpapi":"<b64>"}}}           (legacy, migrated;
//	    DPAPI on Windows, base64 plaintext elsewhere)
//	v3  {"v":3,
//	     "kek":{"backend":"wincred","kid":"<32 hex>"},
//	     "dek":{"nonce":"<b64>","ct":"<b64>"},
//	     "entries":{"name":{"nonce":"<b64>","ct":"<b64>"}}}
//
// v3 is envelope encryption. A random 32-byte KEK lives only in the OS
// credential store named by kek.backend (Keychain, wincred/DPAPI, Secret
// Service) or, as a fallback, in secrets.kek. It wraps a random 32-byte DEK
// with AES-256-GCM; the DEK encrypts each entry with AES-256-GCM under a fresh
// random 96-bit nonce on every write. Authenticated data binds the wrapped DEK
// to its backend and kid, and each entry to the kid and its own name, so
// ciphertexts cannot be swapped between names or replayed into another store.
// Only the 32-byte KEK ever reaches the OS store.
const secretsFormatVersion = 3

const secretsAADPrefix = "createcode-secrets-v3\x00"

type sealedBlob struct {
	Nonce string `json:"nonce"`
	CT    string `json:"ct"`
}

// secretRecord is one stored entry. LegacyDPAPI keeps a v2 Windows DPAPI blob
// that this Windows profile could not decrypt, so migration never destroys a
// credential that belongs to another profile.
type secretRecord struct {
	Nonce       string `json:"nonce,omitempty"`
	CT          string `json:"ct,omitempty"`
	LegacyDPAPI string `json:"legacy_dpapi,omitempty"`
}

type kekRef struct {
	Backend string `json:"backend"`
	KID     string `json:"kid"`
}

type secretsFileV3 struct {
	V       int                     `json:"v"`
	KEK     kekRef                  `json:"kek"`
	DEK     sealedBlob              `json:"dek"`
	Entries map[string]secretRecord `json:"entries"`
}

type secretEntry struct {
	value string
	ok    bool
	raw   *secretRecord // preserved ciphertext when !ok
}

type secretStore struct {
	entries map[string]*secretEntry
	format  int // 0 = no file, 1/2 = legacy, 3 = current
	raw     []byte

	backend    string
	kid        string
	wrappedDEK sealedBlob
	dek        []byte
	// lockErr is set when the master key cannot be obtained. Entries stay
	// unreadable and every write is refused so nothing is overwritten.
	lockErr error
}

func (s *secretStore) wipe() {
	if s != nil {
		zero(s.dek)
		s.dek = nil
	}
}

// SecretStoreStatus describes the credential store without exposing values.
type SecretStoreStatus struct {
	Format     int    // 0 when no store exists yet
	Backend    string // where the master key lives ("" before first write)
	Entries    int
	Unreadable int
	Locked     bool   // master key unavailable; entries preserved, writes refused
	Reason     string // why the store is locked (never contains secret material)
}

// StatusOfSecretStore reports the store's backend and readability.
func StatusOfSecretStore() (SecretStoreStatus, error) {
	store, err := loadSecretStore()
	if err != nil {
		return SecretStoreStatus{}, err
	}
	defer store.wipe()
	st := SecretStoreStatus{Format: store.format, Backend: store.backend, Entries: len(store.entries)}
	for _, e := range store.entries {
		if !e.ok {
			st.Unreadable++
		}
	}
	if store.lockErr != nil {
		st.Locked = true
		st.Reason = store.lockErr.Error()
	}
	return st, nil
}

var secretsMu sync.Mutex

// kekCandidates is swapped by tests to exercise the backend fallback chain.
var kekCandidates = kekBackendCandidates

// updateSecretStore runs fn on the freshly loaded store while holding both an
// in-process and a cross-process lock, then writes the result atomically.
func updateSecretStore(fn func(*secretStore) error) error {
	path := SecretsPath()
	if path == "" {
		return fmt.Errorf("cannot locate the secrets directory")
	}
	secretsMu.Lock()
	defer secretsMu.Unlock()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	unlock, err := lockFileExclusive(filepath.Join(filepath.Dir(path), ".createcode-secrets.lock"))
	if err != nil {
		return fmt.Errorf("lock the credential store: %w", err)
	}
	defer unlock()
	store, err := loadSecretStore()
	if err != nil {
		return err
	}
	defer store.wipe()
	if err := fn(store); err != nil {
		return err
	}
	return writeSecretStore(path, store)
}

// loadSecretStoreMigrating loads the store and, when it is still in a legacy
// format, rewrites it as v3 first so plaintext (v1, and v2 outside Windows)
// does not linger on disk. A failed migration is audited and the legacy data
// is still returned, so a read never fails because of it.
func loadSecretStoreMigrating() (*secretStore, error) {
	store, err := loadSecretStore()
	if err != nil {
		return nil, err
	}
	if store.format != 1 && store.format != 2 || len(store.entries) == 0 {
		return store, nil
	}
	if err := updateSecretStore(func(*secretStore) error { return nil }); err != nil {
		auditSecret("migrate_failed", "", "error="+auditField(err.Error()))
		return store, nil
	}
	store.wipe()
	return loadSecretStore()
}

func loadSecretStore() (*secretStore, error) {
	store := &secretStore{entries: map[string]*secretEntry{}}
	path := SecretsPath()
	if path == "" {
		return store, nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return store, nil
		}
		return nil, err
	}
	if len(strings.TrimSpace(string(data))) == 0 {
		return store, nil
	}
	store.raw = data
	var probe struct {
		V json.RawMessage `json:"v"`
	}
	if err := json.Unmarshal(data, &probe); err != nil {
		return nil, fmt.Errorf("secrets file is not valid JSON")
	}
	switch strings.TrimSpace(string(probe.V)) {
	case "3":
		return decodeSecretStoreV3(store, path, data)
	case "2":
		return decodeSecretStoreV2(store, data)
	}
	out := map[string]string{}
	if err := json.Unmarshal(data, &out); err != nil {
		return nil, fmt.Errorf("secrets file is not valid JSON")
	}
	store.format = 1
	for name, value := range out {
		store.entries[name] = &secretEntry{value: value, ok: true}
	}
	return store, nil
}

func decodeSecretStoreV2(store *secretStore, data []byte) (*secretStore, error) {
	var envelope struct {
		Entries map[string]json.RawMessage `json:"entries"`
	}
	if err := json.Unmarshal(data, &envelope); err != nil || envelope.Entries == nil {
		return nil, fmt.Errorf("secrets file is not valid JSON")
	}
	store.format = 2
	for name, raw := range envelope.Entries {
		var encoded struct {
			DPAPI string `json:"dpapi"`
		}
		if err := json.Unmarshal(raw, &encoded); err != nil || encoded.DPAPI == "" {
			store.entries[name] = &secretEntry{}
			auditSecret("unreadable", name, "malformed entry")
			continue
		}
		value, ok := openLegacyDPAPI(encoded.DPAPI, runtime.GOOS != "windows")
		if !ok {
			store.entries[name] = &secretEntry{raw: &secretRecord{LegacyDPAPI: encoded.DPAPI}}
			auditSecret("unreadable", name, "decrypt failed")
			continue
		}
		store.entries[name] = &secretEntry{value: value, ok: true}
	}
	return store, nil
}

// openLegacyDPAPI decodes a v2 entry. Outside Windows v2 stored base64
// plaintext; a Windows DPAPI blob copied to another OS fails the sanity check
// instead of turning into a garbage credential.
func openLegacyDPAPI(encoded string, plaintextFormat bool) (string, bool) {
	blob, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		return "", false
	}
	if plaintextFormat {
		// A DPAPI blob starts with 01 00 00 00, so NUL bytes or invalid
		// UTF-8 identify a foreign blob; anything else the old store
		// accepted (including tabs) is a genuine value.
		if !utf8.Valid(blob) || strings.ContainsRune(string(blob), 0) || validateSecretValue(string(blob)) != nil {
			return "", false
		}
		return string(blob), true
	}
	plain, err := dpapiUnprotect(blob)
	if err != nil {
		return "", false
	}
	defer zero(plain)
	return string(plain), true
}

func decodeSecretStoreV3(store *secretStore, path string, data []byte) (*secretStore, error) {
	var envelope secretsFileV3
	if err := json.Unmarshal(data, &envelope); err != nil {
		return nil, fmt.Errorf("secrets file is not valid JSON")
	}
	store.format = 3
	store.backend = envelope.KEK.Backend
	store.kid = envelope.KEK.KID
	store.wrappedDEK = envelope.DEK
	store.lockErr = unlockSecretStore(store, filepath.Dir(path))
	if store.lockErr != nil {
		auditSecret("kek_unavailable", "", "backend="+auditField(store.backend))
	}
	for name, rec := range envelope.Entries {
		rec := rec
		switch {
		case rec.LegacyDPAPI != "":
			if runtime.GOOS == "windows" {
				if value, ok := openLegacyDPAPI(rec.LegacyDPAPI, false); ok {
					store.entries[name] = &secretEntry{value: value, ok: true}
					continue
				}
			}
			store.entries[name] = &secretEntry{raw: &rec}
		case store.dek == nil:
			store.entries[name] = &secretEntry{raw: &rec}
		default:
			plain, err := openBlob(store.dek, sealedBlob{Nonce: rec.Nonce, CT: rec.CT}, entryAAD(store.kid, name))
			if err != nil {
				store.entries[name] = &secretEntry{raw: &rec}
				auditSecret("unreadable", name, "decrypt failed")
				continue
			}
			store.entries[name] = &secretEntry{value: string(plain), ok: true}
			zero(plain)
		}
	}
	return store, nil
}

func unlockSecretStore(store *secretStore, dir string) error {
	if !validKID(store.kid) {
		return errors.New("credential store master key id is malformed")
	}
	backend, err := kekBackendByName(store.backend, dir)
	if err != nil {
		return err
	}
	kek, err := loadKEK(backend, store.kid)
	if err != nil {
		if errors.Is(err, errKEKNotFound) {
			return fmt.Errorf("the credential store master key is missing from %s", backend.Name())
		}
		return fmt.Errorf("the credential store master key could not be read from %s: %w", backend.Name(), err)
	}
	defer zero(kek)
	dek, err := openBlob(kek, store.wrappedDEK, dekAAD(store.backend, store.kid))
	if err != nil || len(dek) != kekSize {
		zero(dek)
		return fmt.Errorf("the credential store master key from %s does not match this store", backend.Name())
	}
	store.dek = dek
	return nil
}

func writeSecretStore(path string, store *secretStore) error {
	if store.lockErr != nil {
		return fmt.Errorf("credential store is locked, refusing to overwrite it: %w", store.lockErr)
	}
	dir := filepath.Dir(path)
	var createdBackend kekBackend
	if store.dek == nil {
		candidates, err := kekCandidates(dir)
		if err != nil {
			return err
		}
		var failures error
		for _, backend := range candidates {
			if err := provisionKeys(store, backend); err != nil {
				auditSecret("kek_store_failed", "", "backend="+backend.Name())
				failures = errors.Join(failures, err)
				continue
			}
			createdBackend = backend
			break
		}
		if createdBackend == nil {
			return failures
		}
	}
	envelope := secretsFileV3{
		V:       secretsFormatVersion,
		KEK:     kekRef{Backend: store.backend, KID: store.kid},
		DEK:     store.wrappedDEK,
		Entries: map[string]secretRecord{},
	}
	encrypted := 0
	for name, entry := range store.entries {
		switch {
		case entry.ok:
			blob, err := sealBlob(store.dek, []byte(entry.value), entryAAD(store.kid, name))
			if err != nil {
				auditSecret("encrypt_failed", name, "seal failed")
				return fmt.Errorf("could not encrypt secret %q", name)
			}
			envelope.Entries[name] = secretRecord{Nonce: blob.Nonce, CT: blob.CT}
			encrypted++
		case entry.raw != nil:
			envelope.Entries[name] = *entry.raw
		}
	}
	data, err := json.MarshalIndent(envelope, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	if store.format == 2 && runtime.GOOS == "windows" {
		// v2 on Windows holds only DPAPI ciphertext: keep it once as a
		// recovery copy in case the new master key is ever lost. Legacy
		// formats that hold plaintext are never copied.
		backup := path + ".v2.bak"
		if _, err := os.Stat(backup); os.IsNotExist(err) {
			if err := writeFileAtomic(backup, store.raw); err != nil {
				return err
			}
			auditSecret("migrate", "", "backup="+filepath.Base(backup))
		}
	}
	if err := writeFileAtomic(path, data); err != nil {
		if createdBackend != nil {
			_ = createdBackend.Delete(store.kid)
			kekCache.Delete(createdBackend.Name() + "/" + store.kid)
		}
		return err
	}
	if store.format == 1 || store.format == 2 {
		auditSecret("migrate", "", fmt.Sprintf("from=v%d to=v%d backend=%s", store.format, secretsFormatVersion, store.backend))
		removePlaintextBackup(path + ".bak")
	}
	store.format = secretsFormatVersion
	auditSecret("encrypt", "", fmt.Sprintf("entries=%d", encrypted))
	return nil
}

// provisionKeys generates a new KEK and DEK, stores the KEK in backend, reads
// it back to prove the backend really persisted it, and wraps the DEK.
func provisionKeys(store *secretStore, backend kekBackend) error {
	kidBytes, err := randomBytes(16)
	if err != nil {
		return err
	}
	kid := hex.EncodeToString(kidBytes)
	kek, err := randomBytes(kekSize)
	if err != nil {
		return err
	}
	defer zero(kek)
	dek, err := randomBytes(kekSize)
	if err != nil {
		return err
	}
	if err := backend.Store(kid, kek); err != nil {
		zero(dek)
		return fmt.Errorf("could not store the credential store master key in %s: %w", backend.Name(), err)
	}
	got, err := backend.Load(kid)
	if err != nil || subtle.ConstantTimeCompare(got, kek) != 1 {
		zero(got)
		zero(dek)
		_ = backend.Delete(kid)
		return fmt.Errorf("the credential store master key did not persist in %s", backend.Name())
	}
	zero(got)
	wrapped, err := sealBlob(kek, dek, dekAAD(backend.Name(), kid))
	if err != nil {
		zero(dek)
		_ = backend.Delete(kid)
		return err
	}
	kekCache.Store(backend.Name()+"/"+kid, append([]byte(nil), kek...))
	store.backend, store.kid, store.wrappedDEK, store.dek = backend.Name(), kid, wrapped, dek
	auditSecret("kek_create", "", "backend="+backend.Name())
	return nil
}

func dekAAD(backend, kid string) []byte {
	return []byte(secretsAADPrefix + "dek\x00" + backend + "\x00" + kid)
}

func entryAAD(kid, name string) []byte {
	return []byte(secretsAADPrefix + "entry\x00" + kid + "\x00" + name)
}

func randomBytes(n int) ([]byte, error) {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return nil, fmt.Errorf("could not read random bytes: %w", err)
	}
	return b, nil
}

func newGCM(key []byte) (cipher.AEAD, error) {
	if len(key) != kekSize {
		return nil, errors.New("invalid key length")
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}

func sealBlob(key, plaintext, aad []byte) (sealedBlob, error) {
	aead, err := newGCM(key)
	if err != nil {
		return sealedBlob{}, err
	}
	nonce, err := randomBytes(aead.NonceSize())
	if err != nil {
		return sealedBlob{}, err
	}
	ct := aead.Seal(nil, nonce, plaintext, aad)
	return sealedBlob{Nonce: base64.StdEncoding.EncodeToString(nonce), CT: base64.StdEncoding.EncodeToString(ct)}, nil
}

func openBlob(key []byte, blob sealedBlob, aad []byte) ([]byte, error) {
	aead, err := newGCM(key)
	if err != nil {
		return nil, err
	}
	nonce, err := base64.StdEncoding.DecodeString(blob.Nonce)
	if err != nil || len(nonce) != aead.NonceSize() {
		return nil, errors.New("malformed nonce")
	}
	ct, err := base64.StdEncoding.DecodeString(blob.CT)
	if err != nil || len(ct) < aead.Overhead() {
		return nil, errors.New("malformed ciphertext")
	}
	return aead.Open(nil, nonce, ct, aad)
}

// removePlaintextBackup deletes the plaintext copy that the old v1-to-v2
// migration left in secrets.json.bak, once the store is safely rewritten. Only
// a file that parses as a v1 plaintext map is removed; anything else is left.
func removePlaintextBackup(path string) {
	data, err := os.ReadFile(path)
	if err != nil {
		return
	}
	defer zero(data)
	var plain map[string]string
	if json.Unmarshal(data, &plain) != nil || len(plain) == 0 {
		return
	}
	if err := os.Remove(path); err != nil {
		auditSecret("plaintext_backup_kept", "", "error="+auditField(err.Error()))
		return
	}
	auditSecret("plaintext_backup_removed", "", "file="+filepath.Base(path))
}
