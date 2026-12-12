package review

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestAddListSave(t *testing.T) {
	dir := t.TempDir()
	c1, err := Add(dir, "a.go", 10, "fix this", time.UnixMilli(1000))
	if err != nil {
		t.Fatalf("Add: %v", err)
	}
	if c1.ID != 1 || c1.Path != "a.go" || c1.Line != 10 || c1.Created != 1000 {
		t.Fatalf("comment = %+v", c1)
	}
	if _, err := Add(dir, filepath.Join("sub", "b.go"), 0, "file-level", time.UnixMilli(2000)); err != nil {
		t.Fatal(err)
	}
	if _, err := Add(dir, "a.go", 20, "second", time.UnixMilli(3000)); err != nil {
		t.Fatal(err)
	}

	all := List(dir, "")
	if len(all) != 3 || all[2].ID != 3 {
		t.Fatalf("all = %+v", all)
	}
	onlyA := List(dir, "a.go")
	if len(onlyA) != 2 || onlyA[0].ID != 1 || onlyA[1].ID != 3 {
		t.Fatalf("onlyA = %+v", onlyA)
	}
	if got := List(dir, "sub/b.go"); len(got) != 1 || got[0].Text != "file-level" {
		t.Fatalf("sub = %+v", got)
	}
	raw, err := os.ReadFile(filepath.Join(dir, ".createcode", "comments.json"))
	if err != nil {
		t.Fatal(err)
	}
	if len(raw) == 0 {
		t.Fatalf("store not written")
	}
}

func TestAddValidationAndMissingLoad(t *testing.T) {
	dir := t.TempDir()
	if got := Load(dir); got != nil {
		t.Fatalf("Load(missing) = %+v, want nil", got)
	}
	if _, err := Add(dir, "", 1, "x", time.Now()); err == nil {
		t.Fatalf("empty path: err = nil, want error")
	}
	if _, err := Add(dir, "a.go", 1, "", time.Now()); err == nil {
		t.Fatalf("empty text: err = nil, want error")
	}
}
