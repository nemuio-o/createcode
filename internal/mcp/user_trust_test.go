package mcp

import (
	"os"
	"path/filepath"
	"testing"
)

// A server the user added is turned on and off for every folder at once.
func TestUserServerTrustHoldsInEveryFolder(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("APPDATA", filepath.Join(home, "appdata"))
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, "config"))
	path := filepath.Join(home, ".createcode", "mcp.json")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(`{"servers":{"docs":{"command":"node"}}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	first, second := t.TempDir(), t.TempDir()
	check := func(want bool) {
		t.Helper()
		for _, root := range []string{first, second} {
			if got := Resolve(root).Config.Servers["docs"].Trusted; got != want {
				t.Fatalf("Resolve trusted = %v, want %v", got, want)
			}
			if got := Inspect(root).Config.Servers["docs"].Trusted; got != want {
				t.Fatalf("Inspect trusted = %v, want %v", got, want)
			}
		}
	}
	check(false)
	if err := SetTrusted(first, SourceCreateCodeGen, "docs", true); err != nil {
		t.Fatal(err)
	}
	check(true)
	if err := SetTrusted(second, SourceCreateCodeGen, "docs", false); err != nil {
		t.Fatal(err)
	}
	check(false)
}
