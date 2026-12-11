package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/nemuio-o/createcode/internal/checkpoint"
)

func seedHistory(t *testing.T, root string) {
	t.Helper()
	t.Setenv("CREATECODE_DB", filepath.Join(t.TempDir(), "cc.db"))
	t.Chdir(root)
	if err := os.WriteFile(filepath.Join(root, "a.txt"), []byte("v2\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	st, err := store()
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	cp, err := checkpoint.New(st.DB())
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if err := cp.SaveVersionAtRoot(ctx, "ses", root, "a.txt", true, []byte("v1\n"), time.UnixMilli(1000), "run_1", "edit"); err != nil {
		t.Fatal(err)
	}
	if err := cp.SaveVersionAtRoot(ctx, "ses", root, "a.txt", true, []byte("v0\n"), time.UnixMilli(2000), "run_2", "write"); err != nil {
		t.Fatal(err)
	}
}

func TestHistoryCmdListAndRestore(t *testing.T) {
	root := t.TempDir()
	seedHistory(t, root)

	out := captureStdout(t, func() {
		if err := historyCmd([]string{"a.txt", "--json"}); err != nil {
			t.Fatalf("historyCmd: %v", err)
		}
	})
	var items []checkpoint.Version
	if err := json.Unmarshal([]byte(out), &items); err != nil {
		t.Fatalf("json = %q: %v", out, err)
	}
	if len(items) != 2 || items[0].Index != 1 || items[1].Index != 2 {
		t.Fatalf("items = %+v", items)
	}
	if items[0].RunID != "run_2" || items[0].Operation != "write" || items[1].Operation != "edit" {
		t.Fatalf("metadata = %+v", items)
	}

	out = captureStdout(t, func() {
		if err := historyCmd([]string{"a.txt", "--restore", "1"}); err != nil {
			t.Fatalf("historyCmd restore without --yes: %v", err)
		}
	})
	if !strings.Contains(out, "aborted") || !strings.Contains(out, "+1/-1") {
		t.Fatalf("preview out = %q", out)
	}
	if got, _ := os.ReadFile(filepath.Join(root, "a.txt")); string(got) != "v2\n" {
		t.Fatalf("restore without --yes changed the file to %q", got)
	}

	captureStdout(t, func() {
		if err := historyCmd([]string{"a.txt", "--restore", "1", "--yes"}); err != nil {
			t.Fatalf("historyCmd restore: %v", err)
		}
	})
	if got, _ := os.ReadFile(filepath.Join(root, "a.txt")); string(got) != "v0\n" {
		t.Fatalf("restored file = %q", got)
	}

	captureStdout(t, func() {
		if err := historyCmd([]string{"a.txt", "--restore", "1", "--yes"}); err != nil {
			t.Fatalf("historyCmd undo: %v", err)
		}
	})
	if got, _ := os.ReadFile(filepath.Join(root, "a.txt")); string(got) != "v2\n" {
		t.Fatalf("undo file = %q", got)
	}
}

func TestHistoryCmdRestoreByHash(t *testing.T) {
	root := t.TempDir()
	seedHistory(t, root)
	out := captureStdout(t, func() {
		if err := historyCmd([]string{"a.txt", "--json"}); err != nil {
			t.Fatalf("historyCmd: %v", err)
		}
	})
	var items []checkpoint.Version
	if err := json.Unmarshal([]byte(out), &items); err != nil {
		t.Fatal(err)
	}
	hash := items[1].Hash
	captureStdout(t, func() {
		if err := historyCmd([]string{"a.txt", "--restore", hash, "--yes"}); err != nil {
			t.Fatalf("historyCmd restore by hash: %v", err)
		}
	})
	if got, _ := os.ReadFile(filepath.Join(root, "a.txt")); string(got) != "v1\n" {
		t.Fatalf("restored file = %q", got)
	}
}

func TestHistoryCmdRejectsPathEscape(t *testing.T) {
	root := t.TempDir()
	t.Chdir(root)
	t.Setenv("CREATECODE_DB", filepath.Join(t.TempDir(), "cc.db"))
	if err := historyCmd([]string{"../escape.txt"}); err == nil {
		t.Fatal("historyCmd accepted a path outside the workspace")
	}
}

func TestHistoryCmdEmpty(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Setenv("CREATECODE_DB", filepath.Join(t.TempDir(), "cc.db"))
	out := captureStdout(t, func() {
		if err := historyCmd([]string{"missing.txt"}); err != nil {
			t.Fatalf("historyCmd: %v", err)
		}
	})
	if !strings.Contains(out, "no history") {
		t.Fatalf("out = %q", out)
	}
}
