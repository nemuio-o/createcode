package run

import (
	"context"
	"testing"
)

func TestBeginChildLinksParent(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	parent, _, err := s.Begin(ctx, "ses_1")
	if err != nil {
		t.Fatal(err)
	}
	child, _, err := s.BeginChild(ctx, "ses_1", parent)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Finish(ctx, child, StatusCompleted); err != nil {
		t.Fatal(err)
	}
	kids, err := s.ListChildRuns(ctx, parent, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(kids) != 1 || kids[0].ID != child || kids[0].ParentRunID != parent || kids[0].Status != StatusCompleted {
		t.Fatalf("child runs = %+v", kids)
	}
	all, err := s.ListRuns(ctx, 10)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range all {
		if r.ID == parent && r.ParentRunID != "" {
			t.Fatalf("parent has a parent: %+v", r)
		}
	}
}

func TestListChildRunsFilters(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	parent, _, err := s.Begin(ctx, "ses_1")
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if _, _, err := s.BeginChild(ctx, "ses_1", parent); err != nil {
			t.Fatal(err)
		}
	}
	if _, _, err := s.Begin(ctx, "ses_1"); err != nil { // unrelated top-level run
		t.Fatal(err)
	}
	kids, err := s.ListChildRuns(ctx, parent, 10)
	if err != nil || len(kids) != 2 {
		t.Fatalf("child runs = %d, err = %v", len(kids), err)
	}
	if none, err := s.ListChildRuns(ctx, "run_missing", 10); err != nil || len(none) != 0 {
		t.Fatalf("unknown parent = %d, err = %v", len(none), err)
	}
}

func TestChildCounts(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	parent, _, err := s.Begin(ctx, "ses_1")
	if err != nil {
		t.Fatal(err)
	}
	done, _, err := s.BeginChild(ctx, "ses_1", parent)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Finish(ctx, done, StatusCompleted); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.BeginChild(ctx, "ses_1", parent); err != nil { // still running
		t.Fatal(err)
	}
	counts, err := s.ChildCounts(ctx, parent)
	if err != nil {
		t.Fatal(err)
	}
	if counts[StatusCompleted] != 1 || counts[StatusRunning] != 1 {
		t.Fatalf("counts = %+v", counts)
	}
}
