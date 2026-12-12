package main

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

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
