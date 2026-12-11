package tool

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestCopyToolFile(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "a.txt", "hello")
	ws, err := NewWorkspace(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := (CopyTool{WS: ws}).Run(context.Background(), json.RawMessage(`{"from":"a.txt","to":"sub/b.txt"}`)); err != nil {
		t.Fatalf("copy: %v", err)
	}
	if got := readFile(t, dir, filepath.Join("sub", "b.txt")); got != "hello" {
		t.Fatalf("copied = %q", got)
	}
	if got := readFile(t, dir, "a.txt"); got != "hello" {
		t.Fatalf("source changed: %q", got)
	}

	// Copying a file into an existing directory uses the basename.
	if err := os.MkdirAll(filepath.Join(dir, "dest"), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := (CopyTool{WS: ws}).Run(context.Background(), json.RawMessage(`{"from":"a.txt","to":"dest"}`)); err != nil {
		t.Fatalf("copy into dir: %v", err)
	}
	if got := readFile(t, dir, filepath.Join("dest", "a.txt")); got != "hello" {
		t.Fatalf("copied into dir = %q", got)
	}
}

func TestCopyToolOverwrite(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "a.txt", "A")
	writeFile(t, dir, "b.txt", "B")
	ws, err := NewWorkspace(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := (CopyTool{WS: ws}).Run(context.Background(), json.RawMessage(`{"from":"a.txt","to":"b.txt"}`)); err == nil {
		t.Fatalf("overwrite without flag: err = nil, want error")
	}
	if _, err := (CopyTool{WS: ws}).Run(context.Background(), json.RawMessage(`{"from":"a.txt","to":"b.txt","overwrite":true}`)); err != nil {
		t.Fatalf("overwrite: %v", err)
	}
	if got := readFile(t, dir, "b.txt"); got != "A" {
		t.Fatalf("overwritten = %q", got)
	}
}

func TestCopyToolSkipsIdenticalFileWithoutOverwrite(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "a.txt", "same")
	writeFile(t, dir, "b.txt", "same")
	ws, err := NewWorkspace(dir)
	if err != nil {
		t.Fatal(err)
	}
	beforeWrites := 0
	ws.SetBeforeWrite(func(string, bool, []byte) { beforeWrites++ })
	beforeInfo, err := os.Stat(filepath.Join(dir, "b.txt"))
	if err != nil {
		t.Fatal(err)
	}
	fixedTime := time.Unix(123, 0)
	if err := os.Chtimes(filepath.Join(dir, "b.txt"), fixedTime, fixedTime); err != nil {
		t.Fatal(err)
	}
	if _, err := (CopyTool{WS: ws}).Run(context.Background(), json.RawMessage(`{"from":"a.txt","to":"b.txt"}`)); err != nil {
		t.Fatalf("identical copy: %v", err)
	}
	if beforeWrites != 0 {
		t.Fatalf("physical writes = %d, want 0", beforeWrites)
	}
	afterInfo, err := os.Stat(filepath.Join(dir, "b.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if !afterInfo.ModTime().Equal(fixedTime) || afterInfo.Size() != beforeInfo.Size() || afterInfo.Mode().Perm() != beforeInfo.Mode().Perm() {
		t.Fatalf("destination changed: before=%+v after=%+v", beforeInfo, afterInfo)
	}
}

func TestCopyToolRejectsIdenticalContentWithDifferentMode(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "a.txt", "same")
	writeFile(t, dir, "b.txt", "same")
	if err := os.Chmod(filepath.Join(dir, "a.txt"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(filepath.Join(dir, "b.txt"), 0o644); err != nil {
		t.Fatal(err)
	}
	srcInfo, err := os.Stat(filepath.Join(dir, "a.txt"))
	if err != nil {
		t.Fatal(err)
	}
	dstInfo, err := os.Stat(filepath.Join(dir, "b.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if srcInfo.Mode().Perm() == dstInfo.Mode().Perm() {
		t.Skip("platform does not expose distinct regular-file permission bits")
	}
	ws, err := NewWorkspace(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := (CopyTool{WS: ws}).Run(context.Background(), json.RawMessage(`{"from":"a.txt","to":"b.txt"}`)); err == nil {
		t.Fatal("identical content with different mode unexpectedly succeeded")
	}
}

func TestCopyToolDir(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "src", "inner"), 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, dir, filepath.Join("src", "inner", "x.txt"), "x")
	writeFile(t, dir, filepath.Join("src", "top.txt"), "t")
	ws, err := NewWorkspace(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := (CopyTool{WS: ws}).Run(context.Background(), json.RawMessage(`{"from":"src","to":"src/nested"}`)); err == nil {
		t.Fatalf("copy dir into itself: err = nil, want error")
	}
	if _, err := (CopyTool{WS: ws}).Run(context.Background(), json.RawMessage(`{"from":"src","to":"dst"}`)); err != nil {
		t.Fatalf("copy dir: %v", err)
	}
	if got := readFile(t, dir, filepath.Join("dst", "inner", "x.txt")); got != "x" {
		t.Fatalf("copied dir = %q", got)
	}
	if _, err := (CopyTool{WS: ws}).Run(context.Background(), json.RawMessage(`{"from":"src","to":"dst"}`)); err == nil {
		t.Fatalf("copy onto existing dir: err = nil, want error")
	}
}

func TestCopyToolErrors(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "a.txt", "A")
	ws, err := NewWorkspace(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []string{
		`{"from":"missing.txt","to":"b.txt"}`,
		`{"from":"a.txt","to":"../escape.txt"}`,
		`{"from":"a.txt","to":"a.txt"}`,
	} {
		if _, err := (CopyTool{WS: ws}).Run(context.Background(), json.RawMessage(c)); err == nil {
			t.Fatalf("copy %s: err = nil, want error", c)
		}
	}
}
