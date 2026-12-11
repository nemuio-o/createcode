package run

import (
	"context"
	"strings"
	"testing"
)

func TestGetRun(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	id, _, err := s.Begin(ctx, "ses_1")
	if err != nil {
		t.Fatal(err)
	}
	r, err := s.GetRun(ctx, id)
	if err != nil || r == nil {
		t.Fatalf("GetRun = %v, %v", r, err)
	}
	if r.ID != id || r.SessionID != "ses_1" || r.Status != StatusRunning {
		t.Fatalf("run = %+v", r)
	}
	if missing, err := s.GetRun(ctx, "run_missing"); err != nil || missing != nil {
		t.Fatalf("missing = %v, %v (want nil, nil)", missing, err)
	}
}

func TestListIntentsByRun(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	r1, _, err := s.Begin(ctx, "ses_1")
	if err != nil {
		t.Fatal(err)
	}
	r2, _, err := s.Begin(ctx, "ses_1")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Intent(ctx, r1, "ses_1", "write"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Intent(ctx, r1, "ses_1", "bash"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Intent(ctx, r2, "ses_1", "read"); err != nil {
		t.Fatal(err)
	}
	got, err := s.ListIntentsByRun(ctx, r1, 10)
	if err != nil || len(got) != 2 {
		t.Fatalf("intents = %d, err = %v", len(got), err)
	}
	for _, it := range got {
		if it.RunID != r1 {
			t.Fatalf("intent from another run: %+v", it)
		}
	}
}

func TestRunDetail(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	id, _, err := s.Begin(ctx, "ses_1")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Intent(ctx, id, "ses_1", "write"); err != nil { // no outcome -> pending
		t.Fatal(err)
	}
	openID, err := s.Intent(ctx, id, "ses_1", "bash")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Outcome(ctx, openID, "success"); err != nil {
		t.Fatal(err)
	}
	openID2, err := s.Intent(ctx, id, "ses_1", "bash")
	if err != nil {
		t.Fatal(err)
	}
	_ = openID2 // left without an outcome -> pending
	childID, childLease, err := s.BeginChild(ctx, "ses_1", id)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.SetRunPromptOwned(ctx, childID, childLease, strings.Repeat("p", runDetailChildPromptRunes+1)); err != nil {
		t.Fatal(err)
	}
	if err := s.SetRunResponseOwned(ctx, childID, childLease, strings.Repeat("x", runDetailChildResponseRunes+1)); err != nil {
		t.Fatal(err)
	}
	if err := s.SetRunErrorOwned(ctx, childID, childLease, strings.Repeat("e", runDetailChildErrorRunes+1)); err != nil {
		t.Fatal(err)
	}
	if err := s.FinishOwned(ctx, childID, childLease, StatusCompleted); err != nil {
		t.Fatal(err)
	}

	if err := s.Finish(ctx, id, StatusCompleted); err != nil {
		t.Fatal(err)
	}
	d, err := s.RunDetail(ctx, id)
	if err != nil || d == nil {
		t.Fatalf("detail = %v, %v", d, err)
	}
	if d.Run.Status != StatusCompleted || len(d.Intents) != 3 {
		t.Fatalf("detail = %+v", d)
	}
	if d.Pending != 2 {
		t.Fatalf("pending = %d, want 2", d.Pending)
	}
	if d.ToolCounts["bash"] != 2 || d.ToolCounts["write"] != 1 {
		t.Fatalf("tool counts = %+v", d.ToolCounts)
	}
	if d.Duration < 0 {
		t.Fatalf("duration = %d", d.Duration)
	}
	if len(d.Children) != 1 || len(d.Children[0].Prompt) != runDetailChildPromptRunes || !d.Children[0].PromptTruncated || d.Children[0].Status != StatusCompleted {
		t.Fatalf("child runs = %+v", d.Children)
	}
	if len(d.Children[0].Response) != runDetailChildResponseRunes || !d.Children[0].ResponseTruncated || len(d.Children[0].Error) != runDetailChildErrorRunes || !d.Children[0].ErrorTruncated || d.ChildrenTruncated {
		t.Fatalf("child text bounds = response len(%d)/%v error len(%d)/%v children_truncated=%v", len(d.Children[0].Response), d.Children[0].ResponseTruncated, len(d.Children[0].Error), d.Children[0].ErrorTruncated, d.ChildrenTruncated)
	}
	if missing, err := s.RunDetail(ctx, "run_missing"); err != nil || missing != nil {
		t.Fatalf("missing detail = %v, %v (want nil, nil)", missing, err)
	}
}
