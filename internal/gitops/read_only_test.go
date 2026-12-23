package gitops

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// A read in the background must not take Git's index lock: a commit made at that moment would fail.
// `git diff` takes it to refresh the index as soon as a file is newer than the index says.
func TestReadingDiffsLeavesTheIndexAlone(t *testing.T) {
	ctx := context.Background()
	dir := initRepo(t)
	for name, content := range map[string]string{"changed.txt": "one\n", "touched.txt": "same\n"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for _, args := range [][]string{{"add", "."}, {"commit", "-m", "base"}} {
		if out, err := git(ctx, dir, args...); err != nil {
			t.Fatal(err, out)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "changed.txt"), []byte("two\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	later := time.Now().Add(time.Hour)
	if err := os.Chtimes(filepath.Join(dir, "touched.txt"), later, later); err != nil {
		t.Fatal(err)
	}
	index := filepath.Join(dir, ".git", "index")
	before, err := os.ReadFile(index)
	if err != nil {
		t.Fatal(err)
	}

	status, err := Status(ctx, dir)
	if err != nil || len(status.Files) != 1 || status.Files[0].Path != "changed.txt" {
		t.Fatalf("status = %+v, %v; want changed.txt alone", status, err)
	}
	stats, _, err := LineStats(ctx, dir, status.Files)
	if err != nil || len(stats) != 1 || stats[0].Path != "changed.txt" {
		t.Fatalf("line stats = %+v, %v; want changed.txt alone", stats, err)
	}
	diff, err := Diff(ctx, dir, false)
	if err != nil || !strings.Contains(diff, "+two") || strings.Contains(diff, "touched.txt") {
		t.Fatalf("diff = %q, %v; want changed.txt alone", diff, err)
	}
	if after, err := os.ReadFile(index); err != nil || !bytes.Equal(before, after) {
		t.Fatalf("reading rewrote the index (%v)", err)
	}
}
