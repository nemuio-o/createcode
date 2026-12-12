package session

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/nemuio-o/createcode/internal/provider"
)

func openForkStore(t *testing.T) *Store {
	t.Helper()
	st, err := Open(filepath.Join(t.TempDir(), "fork.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	return st
}

func appendForkMessages(t *testing.T, st *Store, id string) {
	t.Helper()
	messages := []provider.Message{
		{Role: provider.RoleUser, Content: "one"},
		{Role: provider.RoleAssistant, Content: "two"},
		{Role: provider.RoleUser, Content: "three"},
		{Role: provider.RoleAssistant, Content: "four"},
	}
	if err := st.AppendMessages(context.Background(), id, messages); err != nil {
		t.Fatal(err)
	}
}

func TestStoreForkWholeSession(t *testing.T) {
	ctx := context.Background()
	st := openForkStore(t)
	id, err := st.CreateProjectSession(ctx, "alpha", t.TempDir(), "model")
	if err != nil {
		t.Fatal(err)
	}
	appendForkMessages(t, st, id)

	child, err := st.Fork(ctx, id, nil)
	if err != nil {
		t.Fatal(err)
	}
	sess, err := st.GetSession(ctx, child)
	if err != nil {
		t.Fatal(err)
	}
	if sess.Title != "alpha (fork)" || sess.Pinned || sess.Archived {
		t.Fatalf("forked session = %+v", sess)
	}
	msgs, err := st.Messages(ctx, child)
	if err != nil || len(msgs) != 4 {
		t.Fatalf("messages = %d err = %v, want 4", len(msgs), err)
	}
	parent, children, err := st.ForkLineage(ctx, child)
	if err != nil {
		t.Fatal(err)
	}
	if parent == nil || parent.SessionID != id || parent.Seq != -1 || parent.Title != "alpha" {
		t.Fatalf("parent = %+v", parent)
	}
	if len(children) != 0 {
		t.Fatalf("children = %+v, want none", children)
	}
}

func TestStoreForkCutsAtSeq(t *testing.T) {
	ctx := context.Background()
	st := openForkStore(t)
	id, err := st.CreateProjectSession(ctx, "alpha", t.TempDir(), "model")
	if err != nil {
		t.Fatal(err)
	}
	appendForkMessages(t, st, id)

	cut := 1
	child, err := st.Fork(ctx, id, &cut)
	if err != nil {
		t.Fatal(err)
	}
	msgs, err := st.Messages(ctx, child)
	if err != nil {
		t.Fatal(err)
	}
	if len(msgs) != 2 || msgs[0].Message.Content != "one" || msgs[1].Message.Content != "two" {
		t.Fatalf("cut messages = %+v, want the first two", msgs)
	}
	parent, _, err := st.ForkLineage(ctx, child)
	if err != nil {
		t.Fatal(err)
	}
	if parent == nil || parent.Seq != 1 || parent.SessionID != id {
		t.Fatalf("parent = %+v", parent)
	}

	_, children, err := st.ForkLineage(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if len(children) != 1 || children[0].SessionID != child || children[0].Seq != 1 {
		t.Fatalf("children = %+v", children)
	}
}

func TestStoreForkOfTrashedSourceIsActive(t *testing.T) {
	ctx := context.Background()
	st := openForkStore(t)
	id, err := st.CreateProjectSession(ctx, "alpha", t.TempDir(), "model")
	if err != nil {
		t.Fatal(err)
	}
	appendForkMessages(t, st, id)
	if err := st.SetTrashed(ctx, id); err != nil {
		t.Fatal(err)
	}
	child, err := st.Fork(ctx, id, nil)
	if err != nil {
		t.Fatal(err)
	}
	exp, err := st.Export(ctx, child)
	if err != nil {
		t.Fatal(err)
	}
	if exp.TrashedAt != nil {
		t.Fatalf("forked session is trashed: %+v", exp.TrashedAt)
	}
	if exp.Session.Title != "alpha (fork)" {
		t.Fatalf("title = %q", exp.Session.Title)
	}
}

func TestStoreForkUntitledSource(t *testing.T) {
	ctx := context.Background()
	st := openForkStore(t)
	id, err := st.CreateSession(ctx, "", t.TempDir(), "model")
	if err != nil {
		t.Fatal(err)
	}
	child, err := st.Fork(ctx, id, nil)
	if err != nil {
		t.Fatal(err)
	}
	sess, err := st.GetSession(ctx, child)
	if err != nil {
		t.Fatal(err)
	}
	if sess.Title != "Untitled (fork)" {
		t.Fatalf("title = %q, want Untitled (fork)", sess.Title)
	}
}
