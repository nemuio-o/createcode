package run

import (
	"context"
	"testing"
	"time"
)

func TestPrepareRecoveryClassifiesCrashState(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()

	runID, _, err := s.Begin(ctx, "ses_1")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Intent(ctx, runID, "ses_1", "write"); err != nil {
		t.Fatal(err)
	}

	jobID, err := s.EnqueueJob(ctx, "ses_1", "do it", "build", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.ClaimJob(ctx); err != nil { // leaves the job running
		t.Fatal(err)
	}

	future := time.Now().UnixMilli() + 24*3600*1000
	rec, err := s.PrepareRecovery(ctx, future)
	if err != nil {
		t.Fatal(err)
	}
	if rec.Runs != 1 || rec.Intents != 1 || rec.Jobs != 1 {
		t.Fatalf("recover = %+v", rec)
	}
	if len(rec.Unknown) != 1 || rec.Unknown[0].RunID != runID || len(rec.Unknown[0].Tools) != 1 {
		t.Fatalf("unknown runs = %+v", rec.Unknown)
	}
	jobs, err := s.ListJobs(ctx, JobFailed)
	if err != nil || len(jobs) != 1 || jobs[0].ID != jobID {
		t.Fatalf("failed jobs = %+v, err = %v", jobs, err)
	}
}

func TestPrepareRecoveryKeepsJobAndChildRunLinked(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	jobID, err := s.EnqueueJob(ctx, "ses_1", "do it", "build", "")
	if err != nil {
		t.Fatal(err)
	}
	job, err := s.ClaimJobByID(ctx, jobID)
	if err != nil || job == nil {
		t.Fatalf("claim = %+v err=%v", job, err)
	}
	childID, childLease, err := s.BeginChild(ctx, "ses_1", jobID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.IntentOwned(ctx, childID, childLease, "ses_1", "write"); err != nil {
		t.Fatal(err)
	}

	rec, err := s.PrepareRecovery(ctx, time.Now().UnixMilli()+24*3600*1000)
	if err != nil || rec.Runs != 1 || rec.Intents != 1 || rec.Jobs != 1 {
		t.Fatalf("recovery = %+v err=%v", rec, err)
	}
	if len(rec.Unknown) != 1 || rec.Unknown[0].RunID != childID || len(rec.Unknown[0].Tools) != 1 {
		t.Fatalf("unknown = %+v", rec.Unknown)
	}
	child, err := s.GetRun(ctx, childID)
	if err != nil || child.ParentRunID != jobID || child.Status != StatusInterrupted {
		t.Fatalf("child = %+v err=%v", child, err)
	}
	jobs, err := s.ListJobs(ctx, JobFailed)
	if err != nil || len(jobs) != 1 || jobs[0].ID != jobID {
		t.Fatalf("jobs = %+v err=%v", jobs, err)
	}
}

func TestPrepareRecoveryIsIdempotentOnCleanState(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	if _, _, err := s.Begin(ctx, "ses_1"); err != nil { // live lease, not expired
		t.Fatal(err)
	}
	now := time.Now().UnixMilli()
	rec, err := s.PrepareRecovery(ctx, now)
	if err != nil {
		t.Fatal(err)
	}
	if rec.Runs != 0 || rec.Intents != 0 || rec.Jobs != 0 || len(rec.Unknown) != 0 {
		t.Fatalf("clean state recovered something: %+v", rec)
	}
}
