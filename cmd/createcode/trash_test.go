package main

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nemuio-o/createcode/internal/run"
	"github.com/nemuio-o/createcode/internal/session"
)

func TestTrashCmd(t *testing.T) {
	db := filepath.Join(t.TempDir(), "cc.db")
	t.Setenv("CREATECODE_DB", db)

	st, err := session.Open(db)
	if err != nil {
		t.Fatal(err)
	}
	id, err := st.CreateSession(context.Background(), "hello title", "/", "m")
	if err != nil {
		t.Fatal(err)
	}
	st.Close()

	out := captureStdout(t, func() {
		if err := deleteCmd([]string{id, "--trash"}); err != nil {
			t.Fatalf("delete --trash: %v", err)
		}
	})
	if !strings.Contains(out, "trash") {
		t.Fatalf("delete --trash out = %q", out)
	}

	out = captureStdout(t, func() {
		if err := trashCmd([]string{"list"}); err != nil {
			t.Fatalf("trash list: %v", err)
		}
	})
	if !strings.Contains(out, id) || !strings.Contains(out, "hello title") {
		t.Fatalf("trash list out = %q", out)
	}

	out = captureStdout(t, func() {
		if err := trashCmd([]string{"restore", id}); err != nil {
			t.Fatalf("trash restore: %v", err)
		}
	})
	if !strings.Contains(out, "restored") {
		t.Fatalf("trash restore out = %q", out)
	}

	if err := trashCmd([]string{"restore", id}); err == nil {
		t.Fatal("restore of a non-trashed session = nil error")
	}

	captureStdout(t, func() {
		if err := deleteCmd([]string{id, "--trash"}); err != nil {
			t.Fatalf("delete --trash: %v", err)
		}
	})
	if err := trashCmd([]string{"empty"}); err == nil {
		t.Fatal("trash empty without --yes = nil error")
	}

	out = captureStdout(t, func() {
		if err := trashCmd([]string{"empty", "--yes"}); err != nil {
			t.Fatalf("trash empty --yes: %v", err)
		}
	})
	if !strings.Contains(out, "emptied") {
		t.Fatalf("trash empty out = %q", out)
	}

	if err := trashCmd([]string{"bogus"}); err == nil {
		t.Fatal("unknown trash subcommand = nil error")
	}
}

func TestDeleteCmdRejectsActiveRun(t *testing.T) {
	db := filepath.Join(t.TempDir(), "cc.db")
	t.Setenv("CREATECODE_DB", db)

	st, err := session.Open(db)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	id, err := st.CreateSession(ctx, "active", "/", "m")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := run.New(st.DB()); err != nil {
		t.Fatal(err)
	}
	if _, err := st.DB().Exec(`INSERT INTO run(id,session_id,status,time_created,time_updated) VALUES(?,?,?,?,?)`, "run_"+id, id, "running", 1, 1); err != nil {
		t.Fatal(err)
	}
	st.Close()

	err = deleteCmd([]string{id})
	if err == nil || !strings.Contains(err.Error(), "active run") {
		t.Fatalf("delete active session err = %v, want active run refusal", err)
	}

	st2, err := session.Open(db)
	if err != nil {
		t.Fatal(err)
	}
	defer st2.Close()
	if _, err := st2.GetSession(ctx, id); err != nil {
		t.Fatalf("session was deleted despite active run: %v", err)
	}
	if _, err := st2.DB().Exec(`UPDATE run SET status='completed' WHERE session_id=?`, id); err != nil {
		t.Fatal(err)
	}
	st2.Close()
	out := captureStdout(t, func() {
		if err := deleteCmd([]string{id}); err != nil {
			t.Fatalf("delete completed session: %v", err)
		}
	})
	if !strings.Contains(out, "deleted session") {
		t.Fatalf("delete out = %q", out)
	}
}
