package run

import "context"

type RecoverResult struct {
	Runs    int       `json:"runs"`
	Intents int       `json:"intents"`
	Jobs    int       `json:"jobs"`
	Unknown []Unknown `json:"unknown_runs"`
}

func (s *Store) PrepareRecovery(ctx context.Context, now int64) (*RecoverResult, error) {
	runs, intents, err := s.Reconcile(ctx, now)
	if err != nil {
		return nil, err
	}
	jobs, err := s.failStaleRunningJobsAt(ctx, now)
	if err != nil {
		return nil, err
	}
	unknown, err := s.ListUnknown(ctx)
	if err != nil {
		return nil, err
	}
	return &RecoverResult{Runs: runs, Intents: intents, Jobs: jobs, Unknown: unknown}, nil
}
