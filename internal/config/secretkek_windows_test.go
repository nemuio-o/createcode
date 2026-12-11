//go:build windows

package config

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"os"
	"testing"
	"unsafe"
)

func TestDPAPIFileKEKBackendRoundTrip(t *testing.T) {
	b := &dpapiFileKEKBackend{dir: t.TempDir()}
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
		t.Fatal("Load returned a different key")
	}
	zero(got)
	if _, err := b.Load(randomKID(t)); !errors.Is(err, errKEKNotFound) {
		t.Fatalf("Load with a different kid = %v, want errKEKNotFound", err)
	}
	if err := b.Delete(kid); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if _, err := b.Load(kid); !errors.Is(err, errKEKNotFound) {
		t.Fatalf("Load after Delete = %v, want errKEKNotFound", err)
	}
}

func TestDPAPIFileKEKBackendRejectsTamperedBlob(t *testing.T) {
	b := &dpapiFileKEKBackend{dir: t.TempDir()}
	kid := randomKID(t)
	if err := b.Store(kid, testKEK()); err != nil {
		t.Fatalf("Store: %v", err)
	}
	data, err := os.ReadFile(b.path())
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}
	var doc dpapiKEKDocument
	if err := json.Unmarshal(data, &doc); err != nil {
		t.Fatalf("Unmarshal: %v", err)
	}
	doc.DPAPI = base64.StdEncoding.EncodeToString([]byte("this is not a DPAPI blob"))
	tampered, err := json.Marshal(doc)
	if err != nil {
		t.Fatalf("Marshal: %v", err)
	}
	if err := os.WriteFile(b.path(), tampered, 0o600); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	if _, err := b.Load(kid); err == nil {
		t.Fatal("Load accepted a tampered DPAPI blob")
	}
}

// credentialW must match the native CREDENTIALW layout for the active
// architecture: 80 bytes on 64-bit, 52 bytes on 386.
func TestCredentialWSize(t *testing.T) {
	want := uintptr(80)
	if unsafe.Sizeof(uintptr(0)) == 4 {
		want = 52
	}
	if got := unsafe.Sizeof(credentialW{}); got != want {
		t.Fatalf("unsafe.Sizeof(credentialW) = %d, want %d", got, want)
	}
}
