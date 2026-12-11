package run

import (
	"context"
	"errors"
	"testing"
)

func TestWorkDrainsQueue(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	for _, p := range []string{"a", "b", "c"} {
		if _, err := s.EnqueueJob(ctx, "ses_1", p, "plan", ""); err != nil {
			t.Fatal(err)
		}
	}
	var seen []string
	n, err := s.Work(ctx, func(_ context.Context, j Job) error {
		seen = append(seen, j.Prompt)
		return nil
	})
	if err != nil || n != 3 {
		t.Fatalf("Work = %d, %v, want 3", n, err)
	}
	if len(seen) != 3 || seen[0] != "a" || seen[2] != "c" {
		t.Fatalf("order = %v", seen)
	}
	done, err := s.ListJobs(ctx, JobDone)
	if err != nil || len(done) != 3 {
		t.Fatalf("done jobs = %d, err = %v", len(done), err)
	}
	if queued, _ := s.ListJobs(ctx, JobQueued); len(queued) != 0 {
		t.Fatalf("queued left = %d", len(queued))
	}
}

func TestWorkEmptyQueue(t *testing.T) {
	s := newStore(t)
	n, err := s.Work(context.Background(), func(context.Context, Job) error { return nil })
	if err != nil || n != 0 {
		t.Fatalf("Work = %d, %v, want 0", n, err)
	}
}

func TestWorkMarksFailed(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	id, err := s.EnqueueJob(ctx, "ses_1", "boom", "build", "")
	if err != nil {
		t.Fatal(err)
	}
	n, err := s.Work(ctx, func(context.Context, Job) error { return errors.New("boom") })
	if err != nil || n != 1 {
		t.Fatalf("Work = %d, %v", n, err)
	}
	jobs, err := s.ListJobs(ctx, JobFailed)
	if err != nil || len(jobs) != 1 || jobs[0].ID != id || jobs[0].Error != "boom" {
		t.Fatalf("failed jobs = %+v, err = %v", jobs, err)
	}
}

func TestWorkRunnerCancelMarksCancelled(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	if _, err := s.EnqueueJob(ctx, "ses_1", "x", "plan", ""); err != nil {
		t.Fatal(err)
	}
	n, err := s.Work(ctx, func(context.Context, Job) error { return context.Canceled })
	if err != nil || n != 1 {
		t.Fatalf("Work = %d, %v", n, err)
	}
	cancelled, err := s.ListJobs(ctx, JobCancelled)
	if err != nil || len(cancelled) != 1 {
		t.Fatalf("cancelled jobs = %+v, err = %v", cancelled, err)
	}
}

func TestWorkStopsOnContextCancel(t *testing.T) {
	s := newStore(t)
	ctx, cancel := context.WithCancel(context.Background())
	if _, err := s.EnqueueJob(ctx, "ses_1", "x", "plan", ""); err != nil {
		t.Fatal(err)
	}
	n, err := s.Work(ctx, func(context.Context, Job) error {
		cancel() // cancel after the first job completes
		return nil
	})
	if !errors.Is(err, context.Canceled) || n != 1 {
		t.Fatalf("Work = %d, %v, want 1, Canceled", n, err)
	}
	done, _ := s.ListJobs(context.Background(), JobDone)
	if len(done) != 1 {
		t.Fatalf("done = %d, want 1", len(done))
	}
}
