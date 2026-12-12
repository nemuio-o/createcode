package run

import (
	"context"
	"errors"
)

type JobRunner func(ctx context.Context, j Job) error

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
			return processed, nil
		}
		if ctx.Err() != nil {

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

		if ferr := s.FinishJob(context.WithoutCancel(ctx), j.ID, status, msg); ferr != nil {
			return processed, ferr
		}
		processed++
	}
}
