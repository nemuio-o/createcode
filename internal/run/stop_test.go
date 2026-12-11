package run

import (
	"context"
	"testing"
)

func TestRequestStopAndQuery(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	runID, _, err := s.Begin(ctx, "ses_1")
	if err != nil {
		t.Fatal(err)
	}
	if requested, err := s.StopRequested(ctx, runID); err != nil || requested {
		t.Fatalf("initial StopRequested = %v, %v", requested, err)
	}
	if err := s.RequestStop(ctx, runID); err != nil {
		t.Fatal(err)
	}
	if requested, err := s.StopRequested(ctx, runID); err != nil || !requested {
		t.Fatalf("StopRequested = %v, %v, want true", requested, err)
	}
	// Idempotent repeat is fine.
	if err := s.RequestStop(ctx, runID); err != nil {
		t.Fatal(err)
	}
	if requested, _ := s.StopRequested(ctx, "run_missing"); requested {
		t.Fatal("unknown run reported a stop request")
	}
}

func TestRequestStopSession(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	a, _, err := s.Begin(ctx, "ses_a")
	if err != nil {
		t.Fatal(err)
	}
	b, _, err := s.Begin(ctx, "ses_a")
	if err != nil {
		t.Fatal(err)
	}
	other, _, err := s.Begin(ctx, "ses_b")
	if err != nil {
		t.Fatal(err)
	}
	// Completed runs are not flagged.
	done, _, err := s.Begin(ctx, "ses_a")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Finish(ctx, done, StatusCompleted); err != nil {
		t.Fatal(err)
	}

	n, err := s.RequestStopSession(ctx, "ses_a")
	if err != nil || n != 2 {
		t.Fatalf("RequestStopSession = %d, %v, want 2", n, err)
	}
	for _, id := range []string{a, b} {
		if requested, _ := s.StopRequested(ctx, id); !requested {
			t.Fatalf("run %s not flagged", id)
		}
	}
	if requested, _ := s.StopRequested(ctx, other); requested {
		t.Fatal("run in another session was flagged")
	}
	if requested, _ := s.StopRequested(ctx, done); requested {
		t.Fatal("completed run was flagged")
	}
}

func TestFinishClearsStopRequest(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	runID, _, err := s.Begin(ctx, "ses_1")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.RequestStop(ctx, runID); err != nil {
		t.Fatal(err)
	}
	if err := s.Finish(ctx, runID, StatusCancelled); err != nil {
		t.Fatal(err)
	}
	if requested, _ := s.StopRequested(ctx, runID); requested {
		t.Fatal("stop request survived Finish")
	}
}
