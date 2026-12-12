package hooks

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nemuio-o/createcode/internal/workspacetrust"
)

func TestRestrictedModeIgnoresRepositoryHooks(t *testing.T) {
	workspacetrust.IsolateForTest(t)
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, ".createcode"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, ".createcode", "hooks.json"), []byte(`{"pre_tool":["exit 3"]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	r := Load(root)
	if r.Configured() {
		t.Fatal("hooks from an untrusted repository must not be configured")
	}
	found := false
	for _, w := range r.Warnings() {
		found = found || strings.Contains(w, "Restricted Mode")
	}
	if !found {
		t.Fatalf("expected a Restricted Mode warning, got %v", r.Warnings())
	}
	if err := workspacetrust.Set(root, true); err != nil {
		t.Fatal(err)
	}
	if !Load(root).Configured() {
		t.Fatal("hooks should load once the folder is trusted")
	}
}
