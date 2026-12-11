package config

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// kekSize is the length of the master key (KEK) held by the OS credential
// store. Only this 32-byte key ever leaves secrets.json, which keeps every
// backend far below platform limits (wincred blobs cap at 2,560 bytes).
const kekSize = 32

// Backend names recorded in secrets.json. They are part of the on-disk format
// and of the DEK's authenticated data, so never rename one.
const (
	kekBackendFile          = "file"
	kekBackendWincred       = "wincred"
	kekBackendDPAPIFile     = "dpapi-file"
	kekBackendKeychain      = "keychain"
	kekBackendSecretService = "secret-service"
)

// keyringServiceName is the service / target prefix used for OS keyring items.
const keyringServiceName = "CreateCode"

var (
	// errKEKNotFound means the backend works but holds no key for this kid.
	errKEKNotFound = errors.New("credential store master key not found")
	// errKEKUnavailable means the backend cannot be used on this machine or
	// session (no daemon, no cgo, no logon session, ...).
	errKEKUnavailable = errors.New("credential backend unavailable")
)

// kekBackend stores the 32-byte master key outside secrets.json. Implementations
// must never log or wrap the key bytes into an error.
type kekBackend interface {
	// Name is the stable identifier recorded in secrets.json.
	Name() string
	// Available reports whether the backend can be used right now. It must not
	// prompt the user and must return quickly; errors wrap errKEKUnavailable.
	Available() error
	// Load returns the key stored for kid, errKEKNotFound when absent.
	Load(kid string) ([]byte, error)
	// Store persists key for kid, replacing any previous value.
	Store(kid string, key []byte) error
	// Delete removes the key for kid; a missing key is not an error.
	Delete(kid string) error
}

// keyringAccount is the account / item label for a kid. kid is lowercase hex.
func keyringAccount(kid string) string { return "secrets-kek-" + kid }

// validKID accepts the 32-char lowercase hex ids this package generates.
func validKID(kid string) bool {
	if len(kid) != 32 {
		return false
	}
	for _, r := range kid {
		if !(r >= '0' && r <= '9' || r >= 'a' && r <= 'f') {
			return false
		}
	}
	return true
}

// kekBackendByName returns the backend recorded in an existing store. dir is
// the directory holding secrets.json (file-based backends keep their key there).
func kekBackendByName(name, dir string) (kekBackend, error) {
	if name == kekBackendFile {
		return &fileKEKBackend{dir: dir}, nil
	}
	for _, b := range platformKEKBackends(dir) {
		if b.Name() == name {
			return b, nil
		}
	}
	return nil, fmt.Errorf("%w: %q is not supported on this platform", errKEKUnavailable, name)
}

// kekBackendCandidates lists where a brand-new master key may be stored, in
// order. It honours CREATECODE_SECRETS_BACKEND ("auto", "file" or a platform
// backend name; an explicit choice yields exactly that backend, never a silent
// fallback). In auto mode the available OS backends come first and the file
// backend last, so a backend that probes fine but then refuses the write (a
// locked keychain, a dismissed keyring prompt) falls through instead of
// failing the user's save. Test binaries default to the file backend so no
// test ever touches the user's real OS credential store; OS backend tests opt
// in with CREATECODE_TEST_OS_KEYRING=1.
func kekBackendCandidates(dir string) ([]kekBackend, error) {
	choice := strings.ToLower(strings.TrimSpace(os.Getenv("CREATECODE_SECRETS_BACKEND")))
	if choice == "" || choice == "auto" {
		if testing.Testing() && os.Getenv("CREATECODE_TEST_OS_KEYRING") != "1" {
			return []kekBackend{&fileKEKBackend{dir: dir}}, nil
		}
		var out []kekBackend
		for _, b := range platformKEKBackends(dir) {
			if err := b.Available(); err != nil {
				auditSecret("kek_unavailable", "", "backend="+b.Name())
				continue
			}
			out = append(out, b)
		}
		return append(out, &fileKEKBackend{dir: dir}), nil
	}
	b, err := kekBackendByName(choice, dir)
	if err != nil {
		return nil, fmt.Errorf("CREATECODE_SECRETS_BACKEND: %w", err)
	}
	if err := b.Available(); err != nil {
		return nil, fmt.Errorf("CREATECODE_SECRETS_BACKEND=%s: %w", choice, err)
	}
	return []kekBackend{b}, nil
}

// kekCache keeps unwrapped master keys for the process lifetime so a server
// does not hit the keyring (D-Bus / Keychain / wincred) on every request. The
// decrypted credentials themselves are held by provider clients anyway, so the
// cache does not widen exposure beyond the process.
var kekCache sync.Map // backend+"/"+kid -> []byte

// kekFailures remembers recent backend errors per backend+"/"+kid.
var kekFailures sync.Map

const kekFailureTTL = 30 * time.Second

type kekFailure struct {
	at  time.Time
	err error
}

func loadKEK(b kekBackend, kid string) ([]byte, error) {
	cacheKey := b.Name() + "/" + kid
	if v, ok := kekCache.Load(cacheKey); ok {
		return append([]byte(nil), v.([]byte)...), nil
	}
	if v, ok := kekFailures.Load(cacheKey); ok {
		f := v.(kekFailure)
		if time.Since(f.at) < kekFailureTTL {
			return nil, f.err
		}
		kekFailures.Delete(cacheKey)
	}
	key, err := b.Load(kid)
	if err != nil {
		// Remember backend failures (locked keyring, unanswered prompt, no
		// daemon) briefly so a server does not block on the keyring for every
		// request. A missing key is not cached: it is cheap to re-check.
		if !errors.Is(err, errKEKNotFound) {
			kekFailures.Store(cacheKey, kekFailure{at: time.Now(), err: err})
		}
		return nil, err
	}
	if len(key) != kekSize {
		zero(key)
		return nil, fmt.Errorf("credential store master key from %s has the wrong length", b.Name())
	}
	kekCache.Store(cacheKey, append([]byte(nil), key...))
	return key, nil
}

func zero(b []byte) {
	for i := range b {
		b[i] = 0
	}
}

// fileKEKBackend keeps the master key in secrets.kek next to secrets.json
// (0600, owner-only ACL on Windows). It is the fallback when no OS credential
// store is reachable (Linux without a Secret Service daemon, macOS builds
// without cgo, containers). It keeps secrets.json itself useless when copied,
// backed up or committed on its own, but it does not protect against code
// running as the same user — the OS backends are preferred for that reason.
type fileKEKBackend struct{ dir string }

type fileKEKDocument struct {
	V   int    `json:"v"`
	KID string `json:"kid"`
	Key string `json:"key"`
}

func (b *fileKEKBackend) Name() string { return kekBackendFile }

func (b *fileKEKBackend) Available() error {
	if b.dir == "" {
		return fmt.Errorf("%w: no secrets directory", errKEKUnavailable)
	}
	return nil
}

func (b *fileKEKBackend) path() string { return filepath.Join(b.dir, "secrets.kek") }

func (b *fileKEKBackend) Load(kid string) ([]byte, error) {
	data, err := os.ReadFile(b.path())
	if err != nil {
		if os.IsNotExist(err) {
			return nil, errKEKNotFound
		}
		return nil, fmt.Errorf("read master key file: %w", err)
	}
	defer zero(data)
	var doc fileKEKDocument
	if err := json.Unmarshal(data, &doc); err != nil || doc.V != 1 {
		return nil, errors.New("master key file is malformed")
	}
	if doc.KID != kid {
		return nil, errKEKNotFound
	}
	key, err := base64.StdEncoding.DecodeString(doc.Key)
	if err != nil {
		return nil, errors.New("master key file is malformed")
	}
	return key, nil
}

func (b *fileKEKBackend) Store(kid string, key []byte) error {
	if !validKID(kid) || len(key) != kekSize {
		return errors.New("invalid master key")
	}
	data, err := json.Marshal(fileKEKDocument{V: 1, KID: kid, Key: base64.StdEncoding.EncodeToString(key)})
	if err != nil {
		return err
	}
	defer zero(data)
	return writeFileAtomic(b.path(), data)
}

func (b *fileKEKBackend) Delete(kid string) error {
	current, err := b.Load(kid)
	if errors.Is(err, errKEKNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	zero(current)
	if err := os.Remove(b.path()); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}

// writeFileAtomic writes data to path through a same-directory temp file that
// is restricted (0600 / owner-only DACL) before any byte is written, synced,
// and renamed over the target, so readers see either the old or new file and
// the content is never briefly world-readable.
func writeFileAtomic(path string, data []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, "."+filepath.Base(path)+".tmp-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	committed := false
	defer func() {
		if !committed {
			_ = tmp.Close()
			_ = os.Remove(tmpName)
		}
	}()
	if err := secureSecretsFile(tmpName); err != nil {
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		return err
	}
	if err := tmp.Sync(); err != nil {
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := replaceFile(tmpName, path); err != nil {
		return err
	}
	committed = true
	syncDir(dir)
	return nil
}
