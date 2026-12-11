package config

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

// randomKID returns a fresh 32-char lowercase hex key id for tests.
func randomKID(t *testing.T) string {
	t.Helper()
	buf := make([]byte, 16)
	if _, err := rand.Read(buf); err != nil {
		t.Fatalf("read random kid: %v", err)
	}
	return hex.EncodeToString(buf)
}

// testKEK returns a deterministic 32-byte key; the value is not secret.
func testKEK() []byte {
	key := make([]byte, kekSize)
	for i := range key {
		key[i] = byte(i + 1)
	}
	return key
}

func TestFileKEKBackendRoundTrip(t *testing.T) {
	dir := t.TempDir()
	b := &fileKEKBackend{dir: dir}
	kid := randomKID(t)
	key := testKEK()
	if err := b.Store(kid, key); err != nil {
		t.Fatalf("Store: %v", err)
	}
	got, err := b.Load(kid)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if !bytes.Equal(got, key) {
		t.Fatalf("Load returned a different key")
	}
	zero(got)
	if err := b.Delete(kid); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if _, err := b.Load(kid); !errors.Is(err, errKEKNotFound) {
		t.Fatalf("Load after Delete = %v, want errKEKNotFound", err)
	}
}

func TestFileKEKBackendKIDMismatch(t *testing.T) {
	b := &fileKEKBackend{dir: t.TempDir()}
	if err := b.Store(randomKID(t), testKEK()); err != nil {
		t.Fatalf("Store: %v", err)
	}
	if _, err := b.Load(randomKID(t)); !errors.Is(err, errKEKNotFound) {
		t.Fatalf("Load with a different kid = %v, want errKEKNotFound", err)
	}
}

func TestFileKEKBackendRejectsInvalidInput(t *testing.T) {
	b := &fileKEKBackend{dir: t.TempDir()}
	kid := randomKID(t)
	for _, size := range []int{kekSize - 1, kekSize + 1, 0} {
		if err := b.Store(kid, make([]byte, size)); err == nil {
			t.Fatalf("Store accepted a %d-byte key", size)
		}
	}
	if err := b.Store("not-a-kid", testKEK()); err == nil {
		t.Fatal("Store accepted an invalid kid")
	}
}

func TestFileKEKFileMode(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows restricts the file with a DACL, not a POSIX mode")
	}
	dir := t.TempDir()
	b := &fileKEKBackend{dir: dir}
	if err := b.Store(randomKID(t), testKEK()); err != nil {
		t.Fatalf("Store: %v", err)
	}
	info, err := os.Stat(filepath.Join(dir, "secrets.kek"))
	if err != nil {
		t.Fatalf("Stat: %v", err)
	}
	if got := info.Mode().Perm(); got != 0o600 {
		t.Fatalf("secrets.kek mode = %#o, want 0600", got)
	}
}

func TestPlatformKEKBackendsAreKnown(t *testing.T) {
	known := map[string]bool{
		kekBackendWincred:       true,
		kekBackendDPAPIFile:     true,
		kekBackendKeychain:      true,
		kekBackendSecretService: true,
	}
	seen := map[string]bool{}
	for _, b := range platformKEKBackends(t.TempDir()) {
		if !known[b.Name()] {
			t.Fatalf("platformKEKBackends returned unexpected backend %q", b.Name())
		}
		if seen[b.Name()] {
			t.Fatalf("platformKEKBackends returned %q twice", b.Name())
		}
		seen[b.Name()] = true
	}
}

// TestPlatformKEKBackendsRoundTrip only touches the real OS credential stores
// when CREATECODE_TEST_OS_KEYRING=1 so the default test run never writes to the
// developer's login keychain, Credential Manager or keyring.
func TestPlatformKEKBackendsRoundTrip(t *testing.T) {
	if os.Getenv("CREATECODE_TEST_OS_KEYRING") != "1" {
		t.Skip("set CREATECODE_TEST_OS_KEYRING=1 to exercise the real OS credential stores")
	}
	key := testKEK()
	for _, b := range platformKEKBackends(t.TempDir()) {
		b := b
		t.Run(b.Name(), func(t *testing.T) {
			if err := b.Available(); err != nil {
				t.Skipf("backend unavailable: %v", err)
			}
			kid := randomKID(t)
			t.Cleanup(func() { _ = b.Delete(kid) })
			if err := b.Store(kid, key); err != nil {
				t.Fatalf("Store: %v", err)
			}
			got, err := b.Load(kid)
			if err != nil {
				t.Fatalf("Load: %v", err)
			}
			if !bytes.Equal(got, key) {
				t.Fatal("Load returned a different key")
			}
			zero(got)
			if err := b.Delete(kid); err != nil {
				t.Fatalf("Delete: %v", err)
			}
			if _, err := b.Load(kid); !errors.Is(err, errKEKNotFound) {
				t.Fatalf("Load after Delete = %v, want errKEKNotFound", err)
			}
		})
	}
}
