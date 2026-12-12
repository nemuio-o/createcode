package session

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
)

func TestAddListDiffComments(t *testing.T) {
	st, err := Open(filepath.Join(t.TempDir(), "s.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ctx := context.Background()
	id, err := st.CreateSession(ctx, "t", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.AddDiffComment(ctx, DiffComment{SessionID: id, File: "b.go", Line: 10, Body: "second"}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.AddDiffComment(ctx, DiffComment{SessionID: id, File: "a.go", Line: 3, Body: "first", Author: "rev"}); err != nil {
		t.Fatal(err)
	}
	all, err := st.ListDiffComments(ctx, id, "")
	if err != nil || len(all) != 2 {
		t.Fatalf("all = %d, err = %v", len(all), err)
	}
	if all[0].File != "a.go" || all[0].Line != 3 || all[0].Side != "new" || all[0].Author != "rev" {
		t.Fatalf("first = %+v", all[0])
	}
	one, err := st.ListDiffComments(ctx, id, "b.go")
	if err != nil || len(one) != 1 || one[0].Body != "second" {
		t.Fatalf("by file = %+v, err = %v", one, err)
	}
}

func TestReanchorKeepsOriginalConversationSnapshot(t *testing.T) {
	st, err := Open(filepath.Join(t.TempDir(), "comments.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ctx := context.Background()
	id, err := st.CreateSession(ctx, "review", "", "")
	if err != nil {
		t.Fatal(err)
	}
	cid, err := st.AddDiffComment(ctx, DiffComment{SessionID: id, File: "old.go", Line: 4, Body: "Review this", Code: "original", Revision: "before"})
	if err != nil {
		t.Fatal(err)
	}
	before, err := st.Messages(ctx, id)
	if err != nil || len(before) != 1 {
		t.Fatalf("snapshot: %+v %v", before, err)
	}
	c, err := st.GetDiffComment(ctx, id, cid)
	if err != nil {
		t.Fatal(err)
	}
	c.File = "renamed.go"
	c.Line = 8
	c.Code = "current"
	c.Revision = "after"
	if ok, err := st.UpdateDiffComment(ctx, c, c.Version); err != nil || !ok {
		t.Fatalf("reanchor: %v %v", ok, err)
	}
	updated, err := st.GetDiffComment(ctx, id, cid)
	if err != nil || updated.File != "renamed.go" || updated.Line != 8 {
		t.Fatalf("anchor: %+v %v", updated, err)
	}
	after, err := st.Messages(ctx, id)
	if err != nil || len(after) != 1 || after[0].Message.Content != before[0].Message.Content {
		t.Fatal("reanchoring changed the historical conversation")
	}
}

func TestAddDiffCommentValidation(t *testing.T) {
	st, err := Open(filepath.Join(t.TempDir(), "s.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ctx := context.Background()
	id, err := st.CreateSession(ctx, "t", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.AddDiffComment(ctx, DiffComment{SessionID: id, File: "a.go", Body: "  "}); err == nil {
		t.Fatal("empty body accepted")
	}
	if _, err := st.AddDiffComment(ctx, DiffComment{SessionID: id, File: "a.go", Body: "x", Side: "both"}); err == nil {
		t.Fatal("invalid side accepted")
	}
	if _, err := st.AddDiffComment(ctx, DiffComment{SessionID: "ses_missing", File: "a.go", Body: "x"}); err == nil {
		t.Fatal("comment for a nonexistent session accepted")
	}
}

func TestDeleteDiffComment(t *testing.T) {
	st, err := Open(filepath.Join(t.TempDir(), "s.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ctx := context.Background()
	id, err := st.CreateSession(ctx, "t", "", "")
	if err != nil {
		t.Fatal(err)
	}
	cid, err := st.AddDiffComment(ctx, DiffComment{SessionID: id, File: "a.go", Body: "x"})
	if err != nil {
		t.Fatal(err)
	}
	if err := st.DeleteDiffComment(ctx, id, cid); err != nil {
		t.Fatal(err)
	}
	if list, _ := st.ListDiffComments(ctx, id, ""); len(list) != 0 {
		t.Fatalf("comment not deleted: %+v", list)
	}
	if err := st.DeleteDiffComment(ctx, id, cid); !errors.Is(err, ErrMessageNotFound) {
		t.Fatalf("second delete = %v, want ErrMessageNotFound", err)
	}
}

func TestDiffCommentsCascadeOnSessionDelete(t *testing.T) {
	st, err := Open(filepath.Join(t.TempDir(), "s.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ctx := context.Background()
	id, err := st.CreateSession(ctx, "t", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.AddDiffComment(ctx, DiffComment{SessionID: id, File: "a.go", Body: "x"}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.DeleteSession(ctx, id); err != nil {
		t.Fatal(err)
	}
	if list, _ := st.ListDiffComments(ctx, id, ""); len(list) != 0 {
		t.Fatalf("comments survived session delete: %+v", list)
	}
}
