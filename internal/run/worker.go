package run

import (
	"context"
	"errors"
)

// JobRunner executes one claimed job and reports its error (nil = success).
type JobRunner func(ctx context.Context, j Job) error

// Work drains queued jobs, calling runner for each, until the queue is empty or
// ctx is done. Each job is marked done, failed, or cancelled according to the
// runner's outcome. It returns the number of jobs processed. This is the
// resident queue worker that an inline (request-scoped) execution path lacks; it
// claims jobs atomically so several Work calls can run concurrently.
func (s *Store) Work(ctx context.Context, runner JobRunner) (int, error) {
	processed := 0
	for {
		if err := ctx.Err(); err != nil {
			return processed, err
		}
		j, err := s.ClaimJob(ctx)
		if err != nil {
			return processed, err
		}
		if j == nil {
			return processed, nil // queue empty
		}
		if ctx.Err() != nil {
			// Cancelled after claiming and before running: do not run the job.
			_ = s.FinishJob(context.WithoutCancel(ctx), j.ID, JobCancelled, "cancelled")
			return processed, ctx.Err()
		}
		status, msg := JobDone, ""
		if rerr := runner(ctx, *j); rerr != nil {
			status, msg = JobFailed, rerr.Error()
			if errors.Is(rerr, context.Canceled) || errors.Is(rerr, context.DeadlineExceeded) {
				status = JobCancelled
			}
		}
		// Record the terminal state even on cancellation, like Agent.Run does.
		if ferr := s.FinishJob(context.WithoutCancel(ctx), j.ID, status, msg); ferr != nil {
			return processed, ferr
		}
		processed++
	}
}
