//go:build !windows

package config

import (
	"bytes"
	"testing"
)

func TestDPAPINoopRoundTrip(t *testing.T) {
	plain := []byte("sk-plain-noop-12345678")
	cipher, err := dpapiProtect(plain)
	if err != nil {
		t.Fatalf("protect: %v", err)
	}
	if !bytes.Equal(cipher, plain) {
		t.Fatalf("non-Windows protect should be a no-op, got %q", cipher)
	}
	got, err := dpapiUnprotect(cipher)
	if err != nil {
		t.Fatalf("unprotect: %v", err)
	}
	if !bytes.Equal(got, plain) {
		t.Fatalf("round trip = %q, want %q", got, plain)
	}
}
