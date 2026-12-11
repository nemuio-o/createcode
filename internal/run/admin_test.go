package run

import (
	"context"
	"testing"
)

func TestAdminSummaryEmpty(t *testing.T) {
	s := newStore(t)
	got, err := s.AdminSummary(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if got.TotalRuns != 0 || got.Intents != 0 || len(got.Tools) != 0 || len(got.RunsByStatus) != 0 {
		t.Fatalf("empty summary = %+v", got)
	}
}

func TestAdminSummary(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()

	done, _, err := s.Begin(ctx, "ses_1")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Finish(ctx, done, StatusCompleted); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.Begin(ctx, "ses_1"); err != nil { // left running
		t.Fatal(err)
	}
	failed, _, err := s.Begin(ctx, "ses_1")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Finish(ctx, failed, StatusFailed); err != nil {
		t.Fatal(err)
	}

	if _, err := s.Intent(ctx, done, "ses_1", "bash"); err != nil {
		t.Fatal(err)
	}
	okID, err := s.Intent(ctx, done, "ses_1", "bash")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Outcome(ctx, okID, "success"); err != nil {
		t.Fatal(err)
	}
	errID, err := s.Intent(ctx, failed, "ses_1", "write")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Outcome(ctx, errID, "error"); err != nil {
		t.Fatal(err)
	}
	// pending intent (no outcome)
	if _, err := s.Intent(ctx, done, "ses_1", "read"); err != nil {
		t.Fatal(err)
	}

	got, err := s.AdminSummary(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if got.TotalRuns != 3 || got.RunsByStatus[StatusRunning] != 1 || got.RunsByStatus[StatusCompleted] != 1 || got.RunsByStatus[StatusFailed] != 1 {
		t.Fatalf("runs = %+v", got)
	}
	if got.Intents != 4 || got.IntentErrors != 1 || got.PendingIntents != 2 {
		t.Fatalf("intents = %+v", got)
	}
	if len(got.Tools) != 3 || got.Tools[0].Tool != "bash" || got.Tools[0].Count != 2 || got.Tools[0].Errors != 0 {
		t.Fatalf("tools = %+v", got.Tools)
	}
	// Ties (write/read, both count 1) are ordered by name.
	if got.Tools[1].Tool != "read" || got.Tools[2].Tool != "write" {
		t.Fatalf("tool order = %+v", got.Tools)
	}
}
