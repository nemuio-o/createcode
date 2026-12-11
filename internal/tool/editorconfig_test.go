package tool

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeTestFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func readTestFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestEditorConfigNearestWins(t *testing.T) {
	root := t.TempDir()
	sub := filepath.Join(root, "sub")
	writeTestFile(t, filepath.Join(root, ".editorconfig"), "[*]\nend_of_line = crlf\n")
	writeTestFile(t, filepath.Join(sub, ".editorconfig"), "[*]\nend_of_line = lf\n")

	if got := loadEditorConfig(root).EndOfLine; got != "crlf" {
		t.Fatalf("root end_of_line = %q", got)
	}
	if got := loadEditorConfig(sub).EndOfLine; got != "lf" {
		t.Fatalf("sub end_of_line = %q, want lf", got)
	}
}

func TestEditorConfigRootStopsWalk(t *testing.T) {
	root := t.TempDir()
	sub := filepath.Join(root, "sub")
	writeTestFile(t, filepath.Join(root, ".editorconfig"), "[*]\nend_of_line = crlf\n")
	writeTestFile(t, filepath.Join(sub, ".editorconfig"), "root = true\n")

	if got := loadEditorConfig(sub).EndOfLine; got != "" {
		t.Fatalf("end_of_line = %q, want empty (walk should stop)", got)
	}
}

func TestEditorConfigCRLFForNewFile(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "new.txt")
	writeTestFile(t, filepath.Join(root, ".editorconfig"), "[*]\nend_of_line = crlf\n")
	writeTestFile(t, path, "a\nb\n")

	if err := applyEditorConfig(path, false, nil); err != nil {
		t.Fatal(err)
	}
	if got := readTestFile(t, path); got != "a\r\nb\r\n" {
		t.Fatalf("content = %q", got)
	}
}

func TestEditorConfigLFFixesMixedEOL(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "mixed.txt")
	old := "a\r\nb\nc"
	writeTestFile(t, filepath.Join(root, ".editorconfig"), "[*]\nend_of_line = lf\n")
	writeTestFile(t, path, old)

	if err := applyEditorConfig(path, true, []byte(old)); err != nil {
		t.Fatal(err)
	}
	if got := readTestFile(t, path); got != "a\nb\nc" {
		t.Fatalf("content = %q", got)
	}
}

func TestEditorConfigLeavesConsistentFileUntouched(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "lf.txt")
	old := "a\nb"
	writeTestFile(t, filepath.Join(root, ".editorconfig"), "[*]\nend_of_line = crlf\ninsert_final_newline = true\n")
	writeTestFile(t, path, old)

	if err := applyEditorConfig(path, true, []byte(old)); err != nil {
		t.Fatal(err)
	}
	if got := readTestFile(t, path); got != old {
		t.Fatalf("content = %q, want unchanged", got)
	}
}

func TestEditorConfigNoConfigIsNoOp(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "plain.txt")
	writeTestFile(t, path, "a\nb")

	if err := applyEditorConfig(path, false, nil); err != nil {
		t.Fatal(err)
	}
	if got := readTestFile(t, path); got != "a\nb" {
		t.Fatalf("content = %q", got)
	}
}

func TestEditorConfigGlobSectionsAndBraces(t *testing.T) {
	root := t.TempDir()
	writeTestFile(t, filepath.Join(root, ".editorconfig"), "[*.md]\nend_of_line = crlf\n[*.{go,ts}]\nend_of_line = crlf\n")

	txt := filepath.Join(root, "a.txt")
	writeTestFile(t, txt, "x\n")
	if err := applyEditorConfig(txt, false, nil); err != nil {
		t.Fatal(err)
	}
	if got := readTestFile(t, txt); got != "x\n" {
		t.Fatalf("txt content = %q, want unchanged", got)
	}

	for _, name := range []string{"a.md", "a.go", "a.ts"} {
		p := filepath.Join(root, name)
		writeTestFile(t, p, "x\n")
		if err := applyEditorConfig(p, false, nil); err != nil {
			t.Fatal(err)
		}
		if got := readTestFile(t, p); got != "x\r\n" {
			t.Fatalf("%s content = %q", name, got)
		}
	}
}

func TestEditorConfigInsertFinalNewline(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "end.txt")
	writeTestFile(t, filepath.Join(root, ".editorconfig"), "[*]\ninsert_final_newline = true\n")
	writeTestFile(t, path, "a")

	if err := applyEditorConfig(path, false, nil); err != nil {
		t.Fatal(err)
	}
	if got := readTestFile(t, path); got != "a\n" {
		t.Fatalf("content = %q", got)
	}
	if strings.HasSuffix(readTestFile(t, path), "\n\n") {
		t.Fatal("duplicate final newline")
	}
}
