package run

import (
	"context"
	"testing"
)

func TestResumeEligibilityEligible(t *testing.T) {
	s := newStore(t)
	source := makeResumableRun(t, s, "ses_eligible", t.TempDir())

	info, err := s.ResumeEligibility(context.Background(), source)
	if err != nil {
		t.Fatal(err)
	}
	if !info.Eligible || info.Reason != "" || info.ResumedRunID != "" {
		t.Fatalf("eligibility = %+v, want eligible", info)
	}
}

func TestResumeEligibilityReasons(t *testing.T) {
	ctx := context.Background()

	newPlannedRun := func(t *testing.T, sessionID string) (s *Store, runID, leaseID string) {
		t.Helper()
		s = newStore(t)
		runID, leaseID, err := s.Begin(ctx, sessionID)
		if err != nil {
			t.Fatal(err)
		}
		if err := s.SetRunPlanOwned(ctx, runID, leaseID, "finish the goal", "exit 1", 1); err != nil {
			t.Fatal(err)
		}
		return s, runID, leaseID
	}

	t.Run("not_agent", func(t *testing.T) {
		s := newStore(t)
		jobID, err := s.EnqueueJob(ctx, "ses_job", "p", "plan", t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		info, err := s.ResumeEligibility(ctx, jobID)
		if err != nil || info.Reason != "not_agent" {
			t.Fatalf("info=%+v err=%v, want not_agent", info, err)
		}
	})

	t.Run("no_goal", func(t *testing.T) {
		s := newStore(t)
		runID, _, err := s.Begin(ctx, "ses_no_goal")
		if err != nil {
			t.Fatal(err)
		}
		info, err := s.ResumeEligibility(ctx, runID)
		if err != nil || info.Reason != "no_goal" {
			t.Fatalf("info=%+v err=%v, want no_goal", info, err)
		}
	})

	t.Run("completed", func(t *testing.T) {
		s, runID, leaseID := newPlannedRun(t, "ses_completed")
		if err := s.FinishOwned(ctx, runID, leaseID, StatusCompleted); err != nil {
			t.Fatal(err)
		}
		info, err := s.ResumeEligibility(ctx, runID)
		if err != nil || info.Reason != "completed" {
			t.Fatalf("info=%+v err=%v, want completed", info, err)
		}
	})

	t.Run("unknown_outcome_running", func(t *testing.T) {
		s, runID, _ := newPlannedRun(t, "ses_running")
		info, err := s.ResumeEligibility(ctx, runID)
		if err != nil || info.Reason != "unknown_outcome" {
			t.Fatalf("info=%+v err=%v, want unknown_outcome", info, err)
		}
	})

	t.Run("unknown_outcome_interrupted", func(t *testing.T) {
		s, runID, leaseID := newPlannedRun(t, "ses_interrupted")
		if err := s.FinishOwned(ctx, runID, leaseID, StatusInterrupted); err != nil {
			t.Fatal(err)
		}
		info, err := s.ResumeEligibility(ctx, runID)
		if err != nil || info.Reason != "unknown_outcome" {
			t.Fatalf("info=%+v err=%v, want unknown_outcome", info, err)
		}
	})

	t.Run("not_failed", func(t *testing.T) {
		s, runID, leaseID := newPlannedRun(t, "ses_cancelled")
		if err := s.FinishOwned(ctx, runID, leaseID, StatusCancelled); err != nil {
			t.Fatal(err)
		}
		info, err := s.ResumeEligibility(ctx, runID)
		if err != nil || info.Reason != "not_failed" {
			t.Fatalf("info=%+v err=%v, want not_failed", info, err)
		}
	})

	t.Run("not_turn_limit", func(t *testing.T) {
		s, runID, leaseID := newPlannedRun(t, "ses_done")
		if err := s.SetRunProgressOwned(ctx, runID, leaseID, 1, "done"); err != nil {
			t.Fatal(err)
		}
		if err := s.FinishOwned(ctx, runID, leaseID, StatusFailed); err != nil {
			t.Fatal(err)
		}
		info, err := s.ResumeEligibility(ctx, runID)
		if err != nil || info.Reason != "not_turn_limit" {
			t.Fatalf("info=%+v err=%v, want not_turn_limit", info, err)
		}
	})

	t.Run("already_resumed", func(t *testing.T) {
		s := newStore(t)
		source := makeResumableRun(t, s, "ses_resumed", t.TempDir())
		child, err := s.AdmitResumeRun(ctx, source, "resume", "", "plan", 1)
		if err != nil {
			t.Fatal(err)
		}
		info, err := s.ResumeEligibility(ctx, source)
		if err != nil || info.Reason != "already_resumed" || info.ResumedRunID != child || info.Eligible {
			t.Fatalf("info=%+v err=%v, want already_resumed with child %s", info, err, child)
		}
	})

	t.Run("open_intents", func(t *testing.T) {
		s := newStore(t)
		source := makeResumableRun(t, s, "ses_open", t.TempDir())
		if _, err := s.Intent(ctx, source, "ses_open", "write"); err != nil {
			t.Fatal(err)
		}
		info, err := s.ResumeEligibility(ctx, source)
		if err != nil || info.Reason != "open_intents" {
			t.Fatalf("info=%+v err=%v, want open_intents", info, err)
		}
	})

	t.Run("stopped", func(t *testing.T) {
		s := newStore(t)
		source := makeResumableRun(t, s, "ses_stopped", t.TempDir())
		if err := s.RequestStop(ctx, source); err != nil {
			t.Fatal(err)
		}
		info, err := s.ResumeEligibility(ctx, source)
		if err != nil || info.Reason != "stopped" {
			t.Fatalf("info=%+v err=%v, want stopped", info, err)
		}
	})

	t.Run("session_busy", func(t *testing.T) {
		s := newStore(t)
		source := makeResumableRun(t, s, "ses_busy", t.TempDir())
		if _, _, err := s.Begin(ctx, "ses_busy"); err != nil {
			t.Fatal(err)
		}
		info, err := s.ResumeEligibility(ctx, source)
		if err != nil || info.Reason != "session_busy" {
			t.Fatalf("info=%+v err=%v, want session_busy", info, err)
		}
	})
}

func TestResumeEligibilityMissingRun(t *testing.T) {
	s := newStore(t)
	if _, err := s.ResumeEligibility(context.Background(), "run_missing"); err == nil {
		t.Fatal("expected an error for a missing run")
	}
}
