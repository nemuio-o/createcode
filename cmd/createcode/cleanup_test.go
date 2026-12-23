package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/nemuio-o/createcode/internal/server"
	"github.com/nemuio-o/createcode/internal/session"
)

func setupTempWorkspaceEnv(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("USERPROFILE", home)
	t.Setenv("HOME", home)
	t.Setenv("APPDATA", home)
	t.Setenv("XDG_CONFIG_HOME", home)
	t.Setenv("CREATECODE_DB", filepath.Join(home, "cleanup.db"))
	root := server.TemporaryWorkspaceRoot()
	if root == "" {
		t.Fatal("temporary workspace root unavailable")
	}
	return root
}

func createTempWorkspaceSession(t *testing.T, root, op string) session.Session {
	t.Helper()
	st, err := store()
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	sess, err := st.CreateTemporarySession(context.Background(), op, "req-"+op, root, "temp", "m", "owner")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(sess.CWD, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sess.CWD, "file.txt"), []byte("temp"), 0o600); err != nil {
		t.Fatal(err)
	}
	return sess
}

func requireFolderState(t *testing.T, path string, wantExists bool) {
	t.Helper()
	_, err := os.Lstat(path)
	if wantExists && err != nil {
		t.Fatalf("expected %s to exist: %v", path, err)
	}
	if !wantExists && !os.IsNotExist(err) {
		t.Fatalf("expected %s to be removed: %v", path, err)
	}
}

func TestDeleteCmdRemovesTemporaryWorkspace(t *testing.T) {
	root := setupTempWorkspaceEnv(t)
	sess := createTempWorkspaceSession(t, root, "delete-cli")
	out := captureStdout(t, func() {
		if err := deleteCmd([]string{sess.ID}); err != nil {
			t.Fatalf("delete temp session: %v", err)
		}
	})
	if !strings.Contains(out, "deleted session") {
		t.Fatalf("delete out = %q", out)
	}
	requireFolderState(t, filepath.Join(root, sess.ID), false)

	project := t.TempDir()
	marker := filepath.Join(project, "keep.txt")
	if err := os.WriteFile(marker, []byte("keep"), 0o600); err != nil {
		t.Fatal(err)
	}
	st, err := store()
	if err != nil {
		t.Fatal(err)
	}
	id, err := st.CreateProjectSession(context.Background(), "project", project, "m")
	if err != nil {
		st.Close()
		t.Fatal(err)
	}
	st.Close()
	captureStdout(t, func() {
		if err := deleteCmd([]string{id}); err != nil {
			t.Fatalf("delete project session: %v", err)
		}
	})
	if _, err := os.Stat(marker); err != nil {
		t.Fatalf("project workspace removed: %v", err)
	}
}

func TestTrashEmptyRemovesTemporaryWorkspaces(t *testing.T) {
	root := setupTempWorkspaceEnv(t)
	sess := createTempWorkspaceSession(t, root, "trash-cli")
	st, err := store()
	if err != nil {
		t.Fatal(err)
	}
	if err := st.SetTrashed(context.Background(), sess.ID); err != nil {
		st.Close()
		t.Fatal(err)
	}
	st.Close()
	captureStdout(t, func() {
		if err := trashCmd([]string{"empty", "--yes"}); err != nil {
			t.Fatalf("trash empty: %v", err)
		}
	})
	requireFolderState(t, filepath.Join(root, sess.ID), false)
}

func TestPurgeCmdRemovesTemporaryWorkspaces(t *testing.T) {
	root := setupTempWorkspaceEnv(t)
	sess := createTempWorkspaceSession(t, root, "purge-cli")
	st, err := store()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.DB().Exec(`UPDATE sessions SET updated_at=? WHERE id=?`, time.Now().Add(-48*time.Hour).UnixMilli(), sess.ID); err != nil {
		st.Close()
		t.Fatal(err)
	}
	st.Close()
	captureStdout(t, func() {
		if err := purgeCmd([]string{"--older-than", "1", "--yes"}); err != nil {
			t.Fatalf("purge: %v", err)
		}
	})
	requireFolderState(t, filepath.Join(root, sess.ID), false)
}

func TestHousekeepCmdSweepsOrphanedWorkspaces(t *testing.T) {
	root := setupTempWorkspaceEnv(t)
	t.Setenv("CREATECODE_SHARES_DIR", "")
	t.Setenv("CREATECODE_APPROVAL_LOG", "")
	live := createTempWorkspaceSession(t, root, "housekeep-live")
	orphanID := "ses_aaaaaaaaaaaaaaaa"
	orphanFolder := filepath.Join(root, orphanID)
	if err := os.MkdirAll(orphanFolder, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(orphanFolder, "stale.txt"), []byte("stale"), 0o600); err != nil {
		t.Fatal(err)
	}
	// An earlier version deleted the thread and left this row and the folder behind.
	st, err := session.Open(os.Getenv("CREATECODE_DB"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.DB().Exec(`INSERT INTO temporary_session_operations(operation_hash,request_hash,session_id,owner_subject) VALUES('op','req',?,'owner')`, orphanID); err != nil {
		t.Fatal(err)
	}
	// A thread of a server that keeps its own database: this one knows nothing about it.
	otherDB, err := session.Open(filepath.Join(t.TempDir(), "other.db"))
	if err != nil {
		t.Fatal(err)
	}
	other, err := otherDB.CreateTemporarySession(context.Background(), "other", "req", root, "other", "m", "owner")
	if err != nil {
		t.Fatal(err)
	}
	if err := errors.Join(st.Close(), otherDB.Close()); err != nil {
		t.Fatal(err)
	}
	otherFolder := filepath.Join(root, other.ID)
	if err := os.MkdirAll(otherFolder, 0o700); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-2 * time.Hour)
	for _, folder := range []string{orphanFolder, otherFolder} {
		if err := os.Chtimes(folder, old, old); err != nil {
			t.Fatal(err)
		}
	}

	out := captureStdout(t, func() {
		if err := housekeepCmd([]string{"--dry-run"}); err != nil {
			t.Fatalf("housekeep --dry-run: %v", err)
		}
	})
	if !strings.Contains(out, "temporary workspaces") || !strings.Contains(out, "would delete") {
		t.Fatalf("dry-run out = %q", out)
	}
	requireFolderState(t, orphanFolder, true)
	requireFolderState(t, filepath.Join(root, live.ID), true)

	out = captureStdout(t, func() {
		if err := housekeepCmd([]string{"--yes"}); err != nil {
			t.Fatalf("housekeep --yes: %v", err)
		}
	})
	if !strings.Contains(out, "deleted=") {
		t.Fatalf("housekeep out = %q", out)
	}
	requireFolderState(t, orphanFolder, false)
	requireFolderState(t, filepath.Join(root, live.ID), true)
	requireFolderState(t, otherFolder, true)
}
