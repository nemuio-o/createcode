package memory

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLoadMissing(t *testing.T) {
	root := t.TempDir()
	got, err := Load(root)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if got != "" {
		t.Fatalf("Load = %q, want empty", got)
	}
}

func TestAppend(t *testing.T) {
	root := t.TempDir()
	if err := Append(root, "first"); err != nil {
		t.Fatalf("Append: %v", err)
	}
	got, err := Load(root)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if !strings.Contains(got, "# Memory") || !strings.Contains(got, "- first") {
		t.Fatalf("content = %q", got)
	}
	if err := Append(root, "second\nline"); err != nil {
		t.Fatalf("Append: %v", err)
	}
	got, err = Load(root)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if !strings.Contains(got, "- second line") {
		t.Fatalf("content = %q, want folded bullet", got)
	}
	if strings.Contains(got, "second\nline") {
		t.Fatalf("content = %q, internal newline not folded", got)
	}
	if !strings.Contains(got, "- first") {
		t.Fatalf("content = %q, want existing bullet preserved", got)
	}
}

func TestAppendEmpty(t *testing.T) {
	root := t.TempDir()
	if err := Append(root, "   "); err == nil {
		t.Fatal("Append(blank) = nil error")
	}
}

func TestAppendCRLF(t *testing.T) {
	root := t.TempDir()
	if err := Append(root, "a\r\nb\tc"); err != nil {
		t.Fatal(err)
	}
	got, _ := Load(root)
	if !strings.Contains(got, "- a b c") || strings.Contains(got, "\r") {
		t.Fatalf("content = %q, want whitespace folded", got)
	}
}

func TestAppendAddsHeader(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Dir(Path(root)), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(Path(root), []byte("existing notes\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := Append(root, "note"); err != nil {
		t.Fatal(err)
	}
	got, _ := Load(root)
	if !strings.HasPrefix(got, "# Memory") || !strings.Contains(got, "existing notes") || !strings.Contains(got, "- note") {
		t.Fatalf("content = %q, want header added and notes preserved", got)
	}
}

func TestPath(t *testing.T) {
	p := Path("/x")
	if !strings.Contains(p, ".createcode") || !strings.Contains(p, "memory.md") {
		t.Fatalf("Path = %q", p)
	}
}
