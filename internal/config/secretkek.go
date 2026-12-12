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

const kekSize = 32

const (
	kekBackendFile          = "file"
	kekBackendWincred       = "wincred"
	kekBackendDPAPIFile     = "dpapi-file"
	kekBackendKeychain      = "keychain"
	kekBackendSecretService = "secret-service"
)

const keyringServiceName = "CreateCode"

var (
	errKEKNotFound = errors.New("credential store master key not found")

	errKEKUnavailable = errors.New("credential backend unavailable")
)

type kekBackend interface {
	Name() string

	Available() error

	Load(kid string) ([]byte, error)

	Store(kid string, key []byte) error

	Delete(kid string) error
}

func keyringAccount(kid string) string { return "secrets-kek-" + kid }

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

var kekCache sync.Map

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
