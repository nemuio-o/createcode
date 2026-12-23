package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPromoteCmdDryRunConflictAndMove(t *testing.T) {
	root := setupTempWorkspaceEnv(t)
	sess := createTempWorkspaceSession(t, root, "promote-cli")
	st, err := store()
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	project := t.TempDir()
	if err := st.UpsertProject(context.Background(), project, "Project"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(project, "file.txt"), []byte("old"), 0o600); err != nil {
		t.Fatal(err)
	}

	out := captureStdout(t, func() {
		if err := promoteCmd([]string{sess.ID, "--to", project, "--dry-run"}); err != nil {
			t.Fatalf("promote dry run: %v", err)
		}
	})
	if !strings.Contains(out, "conflict  file.txt") {
		t.Fatalf("dry run output = %q", out)
	}
	if data, _ := os.ReadFile(filepath.Join(project, "file.txt")); string(data) != "old" {
		t.Fatalf("dry run changed the destination: %q", data)
	}

	if err := promoteCmd([]string{sess.ID, "--to", project}); err == nil {
		t.Fatal("promote without overwrite must fail on conflicts")
	}
	out = captureStdout(t, func() {
		if err := promoteCmd([]string{sess.ID, "--to", project, "--overwrite", "file.txt"}); err != nil {
			t.Fatalf("promote with overwrite: %v", err)
		}
	})
	if !strings.Contains(out, "moved session") {
		t.Fatalf("promote output = %q", out)
	}
	if data, _ := os.ReadFile(filepath.Join(project, "file.txt")); string(data) != "temp" {
		t.Fatalf("promoted file = %q", data)
	}
	updated, err := st.GetSession(context.Background(), sess.ID)
	if err != nil || updated.CWD != project {
		t.Fatalf("session after promote = %+v, err=%v", updated, err)
	}
	requireFolderState(t, filepath.Join(root, sess.ID), false)
}
