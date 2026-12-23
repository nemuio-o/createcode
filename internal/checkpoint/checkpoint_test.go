package checkpoint

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"testing"
	"time"

	_ "modernc.org/sqlite"
)

func newStore(t *testing.T) *Store {
	t.Helper()
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "cp.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	s, err := New(db)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`CREATE TABLE sessions (id TEXT PRIMARY KEY, cwd TEXT NOT NULL DEFAULT '')`); err != nil {
		t.Fatal(err)
	}
	return s
}

func TestSaveOriginalAndRevert(t *testing.T) {
	root := t.TempDir()
	ctx := context.Background()
	s := newStore(t)

	if err := s.Save(ctx, "ses_1", "a.txt", true, []byte("v1")); err != nil {
		t.Fatal(err)
	}
	if err := s.Save(ctx, "ses_1", "b.txt", false, nil); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(filepath.Join(root, "a.txt"), []byte("v2"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "b.txt"), []byte("new"), 0o644); err != nil {
		t.Fatal(err)
	}

	entries, err := s.Original(ctx, "ses_1")
	if err != nil {
		t.Fatal(err)
	}
	restored, deleted, err := Revert(root, entries)
	if err != nil {
		t.Fatal(err)
	}
	if restored != 1 || deleted != 1 {
		t.Fatalf("restored = %d, deleted = %d", restored, deleted)
	}
	if b, _ := os.ReadFile(filepath.Join(root, "a.txt")); string(b) != "v1" {
		t.Fatalf("a.txt = %q", b)
	}
	if _, err := os.Stat(filepath.Join(root, "b.txt")); !os.IsNotExist(err) {
		t.Fatal("b.txt should have been deleted")
	}
}

func TestRevertRejectsPathEscape(t *testing.T) {
	root := t.TempDir()
	entries := []Entry{{Path: "../escaped.txt", Existed: true, Content: []byte("pwned")}}
	if _, _, err := Revert(root, entries); err == nil {
		t.Fatal("Revert accepted a path outside the workspace")
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(root), "escaped.txt")); !os.IsNotExist(err) {
		t.Fatal("Revert wrote outside the workspace")
	}
}

func TestRevertPrevalidatesEveryPathBeforeChangingFiles(t *testing.T) {
	root := t.TempDir()
	target := filepath.Join(root, "a.txt")
	if err := os.WriteFile(target, []byte("session edit"), 0o644); err != nil {
		t.Fatal(err)
	}
	entries := []Entry{
		{Path: "a.txt", Existed: true, Content: []byte("original")},
		{Path: "../escaped.txt", Existed: true, Content: []byte("outside")},
	}
	if _, _, err := Revert(root, entries); err == nil {
		t.Fatal("Revert accepted a later path escape")
	}
	if got, err := os.ReadFile(target); err != nil || string(got) != "session edit" {
		t.Fatalf("first file changed before validating all paths: %q, err=%v", got, err)
	}
}

func TestRevertReportsDeleteFailureWithProgress(t *testing.T) {
	root := t.TempDir()
	createdDir := filepath.Join(root, "created-dir")
	if err := os.Mkdir(createdDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(createdDir, "user-file.txt"), []byte("keep"), 0o644); err != nil {
		t.Fatal(err)
	}
	entries := []Entry{{Path: "created-dir", Existed: false}}
	restored, deleted, err := Revert(root, entries)
	if err == nil {
		t.Fatal("Revert silently ignored a non-empty directory delete failure")
	}
	failure, ok := err.(*RevertError)
	if !ok || failure.path != "created-dir" || failure.Restored != 0 || failure.Deleted != 0 || restored != 0 || deleted != 0 {
		t.Fatalf("Revert progress=(%d,%d), error=%#v; want path=created-dir progress=(0,0)", restored, deleted, err)
	}
	if got, err := os.ReadFile(filepath.Join(createdDir, "user-file.txt")); err != nil || string(got) != "keep" {
		t.Fatalf("child file = %q, err=%v; want it untouched", got, err)
	}
}

func TestSnapshotUsesCheckpointsAtOrBefore(t *testing.T) {
	ctx := context.Background()
	s := newStore(t)
	base := time.UnixMilli(1000)
	if err := s.SaveAt(ctx, "ses", "a.txt", true, []byte("v1"), base); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveAt(ctx, "ses", "a.txt", true, []byte("v2"), base.Add(2*time.Second)); err != nil {
		t.Fatal(err)
	}

	entries, err := s.Snapshot(ctx, "ses", base.Add(time.Second).UnixMilli())
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || string(entries[0].Content) != "v1" {
		t.Fatalf("snapshot at +1s = %+v", entries)
	}
	entries, err = s.Snapshot(ctx, "ses", base.Add(2*time.Second).UnixMilli())
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || string(entries[0].Content) != "v2" {
		t.Fatalf("snapshot at +2s = %+v", entries)
	}
	entries, err = s.Snapshot(ctx, "ses", base.Add(-time.Second).UnixMilli())
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("snapshot before first checkpoint = %+v", entries)
	}
}

func TestDeleteAfterRemovesLaterCheckpoints(t *testing.T) {
	ctx := context.Background()
	s := newStore(t)
	base := time.UnixMilli(1000)
	if err := s.SaveAt(ctx, "ses", "a.txt", true, []byte("v1"), base); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveAt(ctx, "ses", "a.txt", true, []byte("v2"), base.Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveAt(ctx, "ses", "b.txt", false, nil, base.Add(2*time.Second)); err != nil {
		t.Fatal(err)
	}
	removed, err := s.DeleteAfter(ctx, "ses", base.Add(time.Second).UnixMilli())
	if err != nil {
		t.Fatal(err)
	}
	if removed != 1 {
		t.Fatalf("removed = %d, want 1", removed)
	}
	entries, err := s.Snapshot(ctx, "ses", base.Add(time.Hour).UnixMilli())
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Path != "a.txt" || string(entries[0].Content) != "v2" {
		t.Fatalf("entries = %+v", entries)
	}
}

func TestDiffReportsWorkspaceChanges(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "modified.txt"), []byte("now"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "created-by-session.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	entries := []Entry{
		{Path: "modified.txt", Existed: true, Content: []byte("before")},
		{Path: "restored.txt", Existed: true, Content: []byte("back")},
		{Path: "created-by-session.txt", Existed: false},
		{Path: "unchanged.txt", Existed: true, Content: []byte("same")},
	}
	if err := os.WriteFile(filepath.Join(root, "unchanged.txt"), []byte("same"), 0o644); err != nil {
		t.Fatal(err)
	}
	changes, err := Diff(root, entries)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, c := range changes {
		got[c.Path] = c.Action
	}
	want := map[string]string{
		"modified.txt":           "modified",
		"restored.txt":           "restored",
		"created-by-session.txt": "deleted",
	}
	if len(got) != len(want) {
		t.Fatalf("changes = %+v", changes)
	}
	for path, action := range want {
		if got[path] != action {
			t.Fatalf("changes = %+v, want %s=%s", changes, path, action)
		}
	}
}

func TestOriginalKeepsEarliest(t *testing.T) {
	ctx := context.Background()
	s := newStore(t)
	if err := s.Save(ctx, "ses", "x.txt", true, []byte("first")); err != nil {
		t.Fatal(err)
	}
	if err := s.Save(ctx, "ses", "x.txt", true, []byte("second")); err != nil {
		t.Fatal(err)
	}
	entries, err := s.Original(ctx, "ses")
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || string(entries[0].Content) != "first" {
		t.Fatalf("entries = %+v", entries)
	}
}

func TestNewAtTheSameMomentOnAFreshDatabase(t *testing.T) {
	for round := 0; round < 20; round++ {
		db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "same.db"))
		if err != nil {
			t.Fatal(err)
		}
		db.SetMaxOpenConns(1) // as session.Open does
		start, errs := make(chan struct{}), make(chan error, 8)
		for i := 0; i < cap(errs); i++ {
			go func() {
				<-start
				_, err := New(db)
				errs <- err
			}()
		}
		close(start)
		for i := 0; i < cap(errs); i++ {
			if err := <-errs; err != nil {
				t.Errorf("round %d: %v", round, err)
			}
		}
		db.Close()
	}
}
