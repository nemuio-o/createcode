//go:build linux

package config

import (
	"strings"
	"testing"
)

func TestSecretServiceAttributes(t *testing.T) {
	kid := strings.Repeat("a", 32)
	attrs := kekAttributes(kid)
	if len(attrs) != 2 {
		t.Fatalf("kekAttributes has %d entries, want 2: %v", len(attrs), attrs)
	}
	if got := attrs[ssAttrApplication]; got != ssApplicationID {
		t.Fatalf("application attribute = %q, want %q", got, ssApplicationID)
	}
	if got := attrs[ssAttrKID]; got != kid {
		t.Fatalf("createcode-kek attribute = %q, want %q", got, kid)
	}
}

func TestSecretServiceBackends(t *testing.T) {
	backends := platformKEKBackends(t.TempDir())
	if len(backends) != 1 {
		t.Fatalf("platformKEKBackends returned %d backends, want 1", len(backends))
	}
	if got := backends[0].Name(); got != kekBackendSecretService {
		t.Fatalf("backend name = %q, want %q", got, kekBackendSecretService)
	}
}
