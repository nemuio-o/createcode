package approval

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAppendPermission(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, ".createcode")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "permissions"), []byte("deny=rm\n# keep me\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := AppendPermission(root, "allow", "write"); err != nil {
		t.Fatal(err)
	}
	// Idempotent: re-appending the same line is a no-op.
	if err := AppendPermission(root, "allow", "write"); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(dir, "permissions"))
	if err != nil {
		t.Fatal(err)
	}
	got := string(data)
	if !strings.Contains(got, "deny=rm") || !strings.Contains(got, "# keep me") || !strings.Contains(got, "allow=write") {
		t.Fatalf("permissions = %q", got)
	}
	if strings.Count(got, "allow=write") != 1 {
		t.Fatalf("allow=write duplicated: %q", got)
	}
}

func TestAppendPermissionNewFile(t *testing.T) {
	root := t.TempDir()
	if err := AppendPermission(root, "allow_cmd", "go test ./..."); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(root, ".createcode", "permissions"))
	if err != nil || !strings.Contains(string(data), "allow_cmd=go test ./...") {
		t.Fatalf("permissions = %q, err = %v", data, err)
	}
}
