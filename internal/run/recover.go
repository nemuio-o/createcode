package run

import "context"

// RecoverResult summarizes the state left by an abnormal exit, for a recovery
// flow. It reports what was classified as interrupted; it never re-runs work.
type RecoverResult struct {
	Runs    int       `json:"runs"`    // runs marked interrupted_unknown now
	Intents int       `json:"intents"` // open tool intents closed as interrupted
	Jobs    int       `json:"jobs"`    // jobs left running by a crash, now failed
	Unknown []Unknown `json:"unknown_runs"`
}

// PrepareRecovery reconciles runs whose lease expired and marks jobs left
// running by a crashed process as failed, then returns the interrupted runs for
// the caller to present (review/resume/discard is a user decision). now is the
// wall clock in Unix milliseconds. It is idempotent: a second call after a
// clean state changes nothing.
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
