package checkpoint

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestHistoryOrdersFiltersAndDiffs(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	s := newStore(t)
	base := time.UnixMilli(1000)
	if err := os.WriteFile(filepath.Join(root, "a.txt"), []byte("a\nc\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveVersionAtRoot(ctx, "ses_1", root, "a.txt", true, []byte("a\nb\n"), base.Add(3*time.Second), "run_2", "write"); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveVersionAtRoot(ctx, "ses_1", root, "a.txt", true, []byte("a\nx\n"), base.Add(2*time.Second), "run_1", "edit"); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveVersionAtRoot(ctx, "ses_1", root, "a.txt", true, []byte("a\nb\n"), base, "run_1", "write"); err != nil {
		t.Fatal(err)
	}

	items, err := s.History(ctx, root, "a.txt", "", 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 3 {
		t.Fatalf("items = %d, want 3", len(items))
	}
	if items[0].CreatedAt <= items[1].CreatedAt || items[1].CreatedAt <= items[2].CreatedAt {
		t.Fatalf("not newest first: %+v", items)
	}
	if items[0].Index != 1 || items[1].Index != 2 || items[2].Index != 3 {
		t.Fatalf("indexes = %d,%d,%d", items[0].Index, items[1].Index, items[2].Index)
	}
	if items[0].Operation != "write" || items[1].Operation != "edit" || items[2].Operation != "write" {
		t.Fatalf("operations = %q,%q,%q", items[0].Operation, items[1].Operation, items[2].Operation)
	}
	if items[0].RunID != "run_2" || items[1].RunID != "run_1" {
		t.Fatalf("run ids = %q,%q", items[0].RunID, items[1].RunID)
	}
	for _, item := range items {
		if item.Added != 1 || item.Removed != 1 {
			t.Fatalf("diff stats = +%d/-%d, want +1/-1", item.Added, item.Removed)
		}
		if len(item.Hash) != 64 || item.Size == 0 {
			t.Fatalf("hash/size = %q/%d", item.Hash, item.Size)
		}
	}

	filtered, err := s.History(ctx, root, "a.txt", "ses_1", 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(filtered) != 3 {
		t.Fatalf("filtered = %d, want 3", len(filtered))
	}
	if err := s.SaveVersionAtRoot(ctx, "ses_2", root, "a.txt", true, []byte("a\ny\n"), base.Add(4*time.Second), "run_3", "write"); err != nil {
		t.Fatal(err)
	}
	filtered, err = s.History(ctx, root, "a.txt", "ses_1", 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(filtered) != 3 {
		t.Fatalf("filtered after second session = %d, want 3", len(filtered))
	}
	for _, item := range filtered {
		if item.SessionID != "ses_1" {
			t.Fatalf("session filter leaked %q", item.SessionID)
		}
	}
	limited, err := s.History(ctx, root, "a.txt", "", 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(limited) != 1 || limited[0].SessionID != "ses_2" || limited[0].Index != 1 {
		t.Fatalf("limited = %+v", limited)
	}
}

func TestHistoryEmptyAndBinary(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	s := newStore(t)
	items, err := s.History(ctx, root, "empty.txt", "", 50)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 0 {
		t.Fatalf("empty history = %+v", items)
	}
	if err := os.WriteFile(filepath.Join(root, "bin.dat"), []byte("new\x00data"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveOpAtRoot(ctx, "ses", root, "bin.dat", true, []byte("old\x00data"), "", "write"); err != nil {
		t.Fatal(err)
	}
	items, err = s.History(ctx, root, "bin.dat", "", 50)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 || !items[0].Binary || items[0].Added != 0 || items[0].Removed != 0 {
		t.Fatalf("binary history = %+v", items)
	}
}

func TestRestoreSavesUndoAndReverses(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	s := newStore(t)
	target := filepath.Join(root, "a.txt")
	if err := os.WriteFile(target, []byte("new\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveVersionAtRoot(ctx, "ses", root, "a.txt", true, []byte("old\n"), time.UnixMilli(1000), "run", "write"); err != nil {
		t.Fatal(err)
	}
	items, err := s.History(ctx, root, "a.txt", "", 0)
	if err != nil || len(items) != 1 {
		t.Fatalf("history = %+v, err = %v", items, err)
	}

	preview, err := s.Restore(ctx, root, items[0], false)
	if err != nil {
		t.Fatal(err)
	}
	if !preview.Changed || preview.Restored || preview.UndoSaved {
		t.Fatalf("preview = %+v", preview)
	}
	if got, _ := os.ReadFile(target); string(got) != "new\n" {
		t.Fatalf("preview changed file to %q", got)
	}

	res, err := s.Restore(ctx, root, items[0], true)
	if err != nil {
		t.Fatal(err)
	}
	if !res.Restored || !res.UndoSaved {
		t.Fatalf("restore = %+v", res)
	}
	if got, _ := os.ReadFile(target); string(got) != "old\n" {
		t.Fatalf("file = %q, want old", got)
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), ".filehist-") {
			t.Fatalf("temporary file left behind: %s", entry.Name())
		}
	}

	items, err = s.History(ctx, root, "a.txt", "", 0)
	if err != nil || len(items) != 2 {
		t.Fatalf("history after restore = %+v, err = %v", items, err)
	}
	if items[0].Operation != "write" {
		t.Fatalf("undo operation = %q", items[0].Operation)
	}
	undo, err := s.Restore(ctx, root, items[0], true)
	if err != nil {
		t.Fatal(err)
	}
	if !undo.Restored {
		t.Fatalf("undo = %+v", undo)
	}
	if got, _ := os.ReadFile(target); string(got) != "new\n" {
		t.Fatalf("undo file = %q, want new", got)
	}
}

func TestHistoryAndRestoreStayWithinRecordedWorkspaceRoot(t *testing.T) {
	ctx := context.Background()
	rootA := t.TempDir()
	rootB := t.TempDir()
	s := newStore(t)
	for root, content := range map[string]string{rootA: "current A", rootB: "current B"} {
		if err := os.WriteFile(filepath.Join(root, "same.txt"), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.SaveAtRoot(ctx, "session-a", rootA, "same.txt", true, []byte("old A"), time.UnixMilli(1000)); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveAtRoot(ctx, "session-b", rootB, "same.txt", true, []byte("old B"), time.UnixMilli(2000)); err != nil {
		t.Fatal(err)
	}

	versionsA, err := s.History(ctx, rootA, "same.txt", "", 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(versionsA) != 1 || string(versionsA[0].content) != "old A" {
		t.Fatalf("root A history = %+v, want only root A snapshot", versionsA)
	}
	if _, err := s.Restore(ctx, rootB, versionsA[0], true); err == nil {
		t.Fatal("restore accepted a snapshot recorded for another workspace root")
	}
	if got, err := os.ReadFile(filepath.Join(rootB, "same.txt")); err != nil || string(got) != "current B" {
		t.Fatalf("root B file = %q, err = %v, want unchanged", got, err)
	}
}

func TestRestoreToMissingSnapshotDeletesFile(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	s := newStore(t)
	v := Version{Path: "created.txt", SessionID: "ses", Existed: false, Operation: "write"}
	if err := os.WriteFile(filepath.Join(root, "created.txt"), []byte("x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	res, err := s.Restore(ctx, root, v, true)
	if err != nil {
		t.Fatal(err)
	}
	if !res.Changed || !res.Restored || !res.UndoSaved {
		t.Fatalf("restore = %+v", res)
	}
	if _, err := os.Stat(filepath.Join(root, "created.txt")); !os.IsNotExist(err) {
		t.Fatal("created file was not deleted")
	}
}

func TestHistoryRejectsPathEscape(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	s := newStore(t)
	if _, err := s.History(ctx, root, "../escape.txt", "", 0); err == nil {
		t.Fatal("History accepted a path outside the workspace")
	}
	v := Version{Path: "../escape.txt", SessionID: "ses", Existed: true, content: []byte("x")}
	if _, err := s.Restore(ctx, root, v, true); err == nil {
		t.Fatal("Restore accepted a path outside the workspace")
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(root), "escape.txt")); !os.IsNotExist(err) {
		t.Fatal("Restore wrote outside the workspace")
	}
}
