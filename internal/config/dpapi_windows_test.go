//go:build windows

package config

import (
	"bytes"
	"testing"
)

func TestDPAPIRoundTrip(t *testing.T) {
	plain := []byte("sk-round-trip-12345678")
	cipher, err := dpapiProtect(plain)
	if err != nil {
		t.Fatalf("protect: %v", err)
	}
	if bytes.Contains(cipher, plain) {
		t.Fatal("ciphertext contains plaintext")
	}
	got, err := dpapiUnprotect(cipher)
	if err != nil {
		t.Fatalf("unprotect: %v", err)
	}
	if !bytes.Equal(got, plain) {
		t.Fatalf("round trip = %q, want %q", got, plain)
	}
}

func TestDPAPIRejectsForeignCiphertext(t *testing.T) {
	if _, err := dpapiUnprotect([]byte("not a DPAPI blob")); err == nil {
		t.Fatal("garbage ciphertext accepted")
	}
}
