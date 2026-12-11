package run

import (
	"context"
	"errors"
	"testing"
)

func makeFailedRun(t *testing.T, s *Store, sessionID string) (runID, leaseID string) {
	t.Helper()
	ctx := context.Background()
	runID, leaseID, err := s.Begin(ctx, sessionID)
	if err != nil {
		t.Fatal(err)
	}
	return runID, leaseID
}

func finishRun(t *testing.T, s *Store, runID, leaseID, status string) {
	t.Helper()
	if err := s.FinishOwned(context.Background(), runID, leaseID, status); err != nil {
		t.Fatal(err)
	}
}

func TestRetryEligibilityReasons(t *testing.T) {
	ctx := context.Background()

	t.Run("not_agent", func(t *testing.T) {
		s := newStore(t)
		jobID, err := s.EnqueueJob(ctx, "ses_job", "p", "plan", t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		info, err := s.RetryEligibility(ctx, jobID)
		if err != nil || info.Reason != "not_agent" || info.Eligible {
			t.Fatalf("info=%+v err=%v, want not_agent", info, err)
		}
	})

	t.Run("completed", func(t *testing.T) {
		s := newStore(t)
		id, lease := makeFailedRun(t, s, "ses_completed")
		finishRun(t, s, id, lease, StatusCompleted)
		info, err := s.RetryEligibility(ctx, id)
		if err != nil || info.Reason != "completed" {
			t.Fatalf("info=%+v err=%v, want completed", info, err)
		}
	})

	t.Run("unknown_outcome_running", func(t *testing.T) {
		s := newStore(t)
		id, _ := makeFailedRun(t, s, "ses_running")
		info, err := s.RetryEligibility(ctx, id)
		if err != nil || info.Reason != "unknown_outcome" {
			t.Fatalf("info=%+v err=%v, want unknown_outcome", info, err)
		}
	})

	t.Run("unknown_outcome_interrupted", func(t *testing.T) {
		s := newStore(t)
		id, lease := makeFailedRun(t, s, "ses_interrupted")
		finishRun(t, s, id, lease, StatusInterrupted)
		info, err := s.RetryEligibility(ctx, id)
		if err != nil || info.Reason != "unknown_outcome" {
			t.Fatalf("info=%+v err=%v, want unknown_outcome", info, err)
		}
	})

	t.Run("not_failed_cancelled", func(t *testing.T) {
		s := newStore(t)
		id, lease := makeFailedRun(t, s, "ses_cancelled")
		finishRun(t, s, id, lease, StatusCancelled)
		info, err := s.RetryEligibility(ctx, id)
		if err != nil || info.Reason != "not_failed" {
			t.Fatalf("info=%+v err=%v, want not_failed", info, err)
		}
	})

	t.Run("use_resume", func(t *testing.T) {
		s := newStore(t)
		id, lease := makeFailedRun(t, s, "ses_resume")
		if err := s.SetRunPlanOwned(ctx, id, lease, "goal", "exit 1", 1); err != nil {
			t.Fatal(err)
		}
		if err := s.SetRunProgressOwned(ctx, id, lease, 1, "max-turns"); err != nil {
			t.Fatal(err)
		}
		finishRun(t, s, id, lease, StatusFailed)
		info, err := s.RetryEligibility(ctx, id)
		if err != nil || info.Reason != "use_resume" {
			t.Fatalf("info=%+v err=%v, want use_resume", info, err)
		}
	})

	t.Run("open_intents", func(t *testing.T) {
		s := newStore(t)
		id, lease := makeFailedRun(t, s, "ses_open")
		if _, err := s.Intent(ctx, id, "ses_open", "write"); err != nil {
			t.Fatal(err)
		}
		finishRun(t, s, id, lease, StatusFailed)
		info, err := s.RetryEligibility(ctx, id)
		if err != nil || info.Reason != "open_intents" {
			t.Fatalf("info=%+v err=%v, want open_intents", info, err)
		}
	})

	t.Run("newer_run", func(t *testing.T) {
		s := newStore(t)
		id, lease := makeFailedRun(t, s, "ses_newer")
		finishRun(t, s, id, lease, StatusFailed)
		source, err := s.GetRun(ctx, id)
		if err != nil || source == nil {
			t.Fatalf("source run: %+v %v", source, err)
		}
		later, _, err := s.Begin(ctx, "ses_newer")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := s.db.ExecContext(ctx, `UPDATE run SET time_created=? WHERE id=?`, source.CreatedAt+1000, later); err != nil {
			t.Fatal(err)
		}
		info, err := s.RetryEligibility(ctx, id)
		if err != nil || info.Reason != "newer_run" {
			t.Fatalf("info=%+v err=%v, want newer_run", info, err)
		}
	})

	t.Run("session_busy", func(t *testing.T) {
		s := newStore(t)
		id, lease := makeFailedRun(t, s, "ses_busy")
		finishRun(t, s, id, lease, StatusFailed)
		source, err := s.GetRun(ctx, id)
		if err != nil || source == nil {
			t.Fatalf("source run: %+v %v", source, err)
		}
		busy, _, err := s.Begin(ctx, "ses_busy")
		if err != nil {
			t.Fatal(err)
		}
		// Keep the busy run older than the source so newer_run does not fire.
		if _, err := s.db.ExecContext(ctx, `UPDATE run SET time_created=? WHERE id=?`, source.CreatedAt-1000, busy); err != nil {
			t.Fatal(err)
		}
		info, err := s.RetryEligibility(ctx, id)
		if err != nil || info.Reason != "session_busy" {
			t.Fatalf("info=%+v err=%v, want session_busy", info, err)
		}
	})

	t.Run("already_retried", func(t *testing.T) {
		s := newStore(t)
		id, lease := makeFailedRun(t, s, "ses_retried")
		finishRun(t, s, id, lease, StatusFailed)
		child, err := s.AdmitRetryRun(ctx, id, "retry", "", "")
		if err != nil {
			t.Fatal(err)
		}
		info, err := s.RetryEligibility(ctx, id)
		if err != nil || info.Reason != "already_retried" || info.RetriedRunID != child {
			t.Fatalf("info=%+v err=%v, want already_retried with %s", info, err, child)
		}
	})

	t.Run("missing_run", func(t *testing.T) {
		s := newStore(t)
		if _, err := s.RetryEligibility(ctx, "run_missing"); err == nil {
			t.Fatal("expected an error for a missing run")
		}
	})
}

func TestRetryEligibilityEligibleReportsFailedTool(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	id, lease := makeFailedRun(t, s, "ses_eligible")
	okIntent, err := s.Intent(ctx, id, "ses_eligible", "read")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Outcome(ctx, okIntent, "success"); err != nil {
		t.Fatal(err)
	}
	badIntent, err := s.Intent(ctx, id, "ses_eligible", "bash")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Outcome(ctx, badIntent, "error"); err != nil {
		t.Fatal(err)
	}
	finishRun(t, s, id, lease, StatusFailed)
	info, err := s.RetryEligibility(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if !info.Eligible || info.Reason != "" || info.FailedTool != "bash" {
		t.Fatalf("info = %+v, want eligible with failed_tool bash", info)
	}
}

func TestAdmitRetryRunCopiesSourceAndRejectsSecondAttempt(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	id, lease := makeFailedRun(t, s, "ses_admit")
	if _, err := s.db.ExecContext(ctx, `UPDATE run SET mode='build',cwd=?,agent_name='reviewer' WHERE id=?`, t.TempDir(), id); err != nil {
		t.Fatal(err)
	}
	if err := s.SetRunTimeout(ctx, id, 5000); err != nil {
		t.Fatal(err)
	}
	finishRun(t, s, id, lease, StatusFailed)

	child, err := s.AdmitRetryRun(ctx, id, "retry prompt", "", "")
	if err != nil {
		t.Fatal(err)
	}
	got, err := s.GetRun(ctx, child)
	if err != nil || got == nil {
		t.Fatalf("child run = %+v, err = %v", got, err)
	}
	if got.Status != StatusPending || got.ParentRunID != id || got.SessionID != "ses_admit" ||
		got.Prompt != "retry prompt" || got.Mode != "build" || got.CWD == "" ||
		got.AgentName != "reviewer" || got.TimeoutMS != 5000 {
		t.Fatalf("retry child = %+v", got)
	}
	if _, err := s.AdmitRetryRun(ctx, id, "retry prompt", "", ""); !errors.Is(err, ErrAlreadyRetried) {
		t.Fatalf("second admission error = %v, want ErrAlreadyRetried", err)
	}
}

func TestAdmitRetryRunRejectsIneligible(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	id, lease := makeFailedRun(t, s, "ses_ineligible")
	finishRun(t, s, id, lease, StatusCompleted)
	_, err := s.AdmitRetryRun(ctx, id, "retry", "", "")
	if !errors.Is(err, ErrNotRetryable) {
		t.Fatalf("error = %v, want ErrNotRetryable", err)
	}
	if reason := RetryReason(err); reason != "completed" {
		t.Fatalf("reason = %q, want completed", reason)
	}
}

func TestRunTimeoutColumnRoundTrip(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	id, _, err := s.Begin(ctx, "ses_timeout")
	if err != nil {
		t.Fatal(err)
	}
	def, err := s.GetRun(ctx, id)
	if err != nil || def == nil || def.TimeoutMS != 0 {
		t.Fatalf("default run = %+v, err = %v", def, err)
	}
	if err := s.SetRunTimeout(ctx, id, 1500); err != nil {
		t.Fatal(err)
	}
	got, err := s.GetRun(ctx, id)
	if err != nil || got == nil || got.TimeoutMS != 1500 {
		t.Fatalf("run = %+v, err = %v, want timeout 1500", got, err)
	}
	list, err := s.ListRunsBySession(ctx, "ses_timeout", 10)
	if err != nil || len(list) != 1 || list[0].TimeoutMS != 1500 {
		t.Fatalf("list = %+v, err = %v", list, err)
	}
}
