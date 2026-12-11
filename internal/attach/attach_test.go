package attach

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLoad(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "a.txt"), []byte("hello"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(root, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "sub", "b.txt"), []byte("world"), 0o644); err != nil {
		t.Fatal(err)
	}
	files, err := Load(root, []string{"a.txt", "sub/b.txt"})
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 2 {
		t.Fatalf("len = %d, want 2", len(files))
	}
	if files[0].Path != "a.txt" || files[0].Content != "hello" {
		t.Fatalf("files[0] = %#v", files[0])
	}
	if files[1].Path != "sub/b.txt" || files[1].Content != "world" {
		t.Fatalf("files[1] = %#v", files[1])
	}
	abs, err := Load(root, []string{filepath.Join(root, "a.txt")})
	if err != nil {
		t.Fatal(err)
	}
	if len(abs) != 1 || abs[0].Content != "hello" {
		t.Fatalf("abs = %#v", abs)
	}
}

func TestLoadErrors(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "a.txt"), []byte("hello"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(root, []string{"missing.txt"}); err == nil {
		t.Fatal("missing file = nil error")
	}
	if _, err := Load(root, []string{"."}); err == nil {
		t.Fatal("directory = nil error")
	}
	if _, err := Load(root, []string{"../escape.txt"}); err == nil {
		t.Fatal("escape = nil error")
	}
	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "e.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(root, []string{filepath.Join(outside, "e.txt")}); err == nil {
		t.Fatal("absolute path outside root = nil error")
	}
	if _, err := Load(root, []string{""}); err == nil {
		t.Fatal("empty path = nil error")
	}
}

// A symlink inside root pointing outside must be rejected.
func TestLoadSymlinkEscape(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "secret.txt"), []byte("secret"), 0o644); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(root, "link.txt")
	if err := os.Symlink(filepath.Join(outside, "secret.txt"), link); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	if _, err := Load(root, []string{"link.txt"}); err == nil {
		t.Fatal("symlink escape = nil error")
	}
}

func TestRender(t *testing.T) {
	if out := Render("do it", nil); out != "do it" {
		t.Fatalf("empty files = %q", out)
	}
	out := Render("do it", []File{{Path: "a.txt", Content: "hello"}})
	if !strings.Contains(out, "do it\n\n### Included: a.txt\n```\nhello\n```") {
		t.Fatalf("out = %q", out)
	}
	if strings.HasSuffix(out, "\n") {
		t.Fatalf("trailing newline not trimmed: %q", out)
	}
	multi := Render("do it", []File{
		{Path: "a.txt", Content: "hello"},
		{Path: "b.txt", Content: "world"},
	})
	if !strings.Contains(multi, "### Included: a.txt") || !strings.Contains(multi, "### Included: b.txt") {
		t.Fatalf("multi = %q", multi)
	}
}
