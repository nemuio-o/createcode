package session

import (
	"context"
	"path/filepath"
	"testing"
)

func TestSessionMode(t *testing.T) {
	st := openTemp(t)
	defer st.Close()
	ctx := context.Background()
	id, err := st.CreateSession(ctx, "t", "/x", "m")
	if err != nil {
		t.Fatal(err)
	}
	if err := st.SetSessionMode(ctx, id, "plan"); err != nil {
		t.Fatal(err)
	}
	sess, err := st.GetSession(ctx, id)
	if err != nil || sess.Mode != "plan" {
		t.Fatalf("GetSession mode = %q, err = %v", sess.Mode, err)
	}
	list, err := st.ListSessions(ctx)
	if err != nil || len(list) != 1 || list[0].Mode != "plan" {
		t.Fatalf("list = %+v, err = %v", list, err)
	}
}

func TestSessionModePersistsAcrossReopen(t *testing.T) {
	p := filepath.Join(t.TempDir(), "m.db")
	st, err := Open(p)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	id, err := st.CreateSession(ctx, "t", "/", "m")
	if err != nil {
		t.Fatal(err)
	}
	if err := st.SetSessionMode(ctx, id, "architect"); err != nil {
		t.Fatal(err)
	}
	st.Close()

	st2, err := Open(p)
	if err != nil {
		t.Fatalf("reopen (re-migrate) failed: %v", err)
	}
	defer st2.Close()
	sess, err := st2.GetSession(ctx, id)
	if err != nil || sess.Mode != "architect" {
		t.Fatalf("mode after reopen = %q, err = %v", sess.Mode, err)
	}
}
