package run

import (
	"context"
	"errors"
	"testing"
)

func makeResumableRun(t *testing.T, s *Store, sessionID, cwd string) string {
	t.Helper()
	ctx := context.Background()
	id, lease, err := s.Begin(ctx, sessionID)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.SetRunPlanOwned(ctx, id, lease, "finish the goal", "test -f ready.txt", 2); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.ExecContext(ctx, `UPDATE run SET cwd=?,mode='plan' WHERE id=?`, cwd, id); err != nil {
		t.Fatal(err)
	}
	if err := s.SetRunProgressOwned(ctx, id, lease, 2, "max-turns"); err != nil {
		t.Fatal(err)
	}
	if err := s.FinishOwned(ctx, id, lease, StatusFailed); err != nil {
		t.Fatal(err)
	}
	return id
}

func TestAdmitResumeRunCopiesPlanAndCanOnlyResumeOnce(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	source := makeResumableRun(t, s, "ses_resume", t.TempDir())
	child, err := s.AdmitResumeRun(ctx, source, "resume instruction", t.TempDir(), "plan", 4)
	if err != nil {
		t.Fatal(err)
	}
	got, err := s.GetRun(ctx, child)
	if err != nil {
		t.Fatal(err)
	}
	if got == nil || got.Status != StatusPending || got.ParentRunID != source || got.Prompt != "resume instruction" || got.Goal != "finish the goal" || got.DoneCmd != "test -f ready.txt" || got.MaxTurns != 4 || got.Mode != "plan" {
		t.Fatalf("resumed run = %+v", got)
	}
	if _, err := s.AdmitResumeRun(ctx, source, "resume instruction", got.CWD, got.Mode, 4); !errors.Is(err, ErrResumeAlreadyUsed) {
		t.Fatalf("second resume error = %v, want ErrResumeAlreadyUsed", err)
	}
}

func TestAdmitResumeRunRejectsOpenIntentAndActiveSessionRun(t *testing.T) {
	ctx := context.Background()
	t.Run("open intent", func(t *testing.T) {
		s := newStore(t)
		source := makeResumableRun(t, s, "ses_open_intent", t.TempDir())
		if _, err := s.Intent(ctx, source, "ses_open_intent", "write"); err != nil {
			t.Fatal(err)
		}
		if _, err := s.AdmitResumeRun(ctx, source, "resume", "", "plan", 2); !errors.Is(err, ErrResumeIneligible) {
			t.Fatalf("open intent error = %v, want ErrResumeIneligible", err)
		}
	})
	t.Run("active session run", func(t *testing.T) {
		s := newStore(t)
		source := makeResumableRun(t, s, "ses_active", t.TempDir())
		if _, _, err := s.Begin(ctx, "ses_active"); err != nil {
			t.Fatal(err)
		}
		if _, err := s.AdmitResumeRun(ctx, source, "resume", "", "plan", 2); !errors.Is(err, ErrSessionRunActive) {
			t.Fatalf("active session error = %v, want ErrSessionRunActive", err)
		}
	})
}
