package run

import (
	"context"
	"time"
)

// RequestStop records a stop request for a run so that a process other than the
// one running it (e.g. a separate `stop` command) can signal cancellation.
// Recording a request does not itself change the run: a runner must poll
// StopRequested and cancel its own context.
func (s *Store) RequestStop(ctx context.Context, runID string) error {
	_, err := s.db.ExecContext(ctx,
		`INSERT OR REPLACE INTO run_stop(run_id,requested_at) VALUES(?,?)`,
		runID, time.Now().UnixMilli())
	return err
}

// RequestStopSession requests a stop for every running run in a session and
// returns how many were flagged.
func (s *Store) RequestStopSession(ctx context.Context, sessionID string) (int, error) {
	res, err := s.db.ExecContext(ctx,
		`INSERT OR REPLACE INTO run_stop(run_id,requested_at)
		 SELECT id, ? FROM run WHERE session_id=? AND status='running'`,
		time.Now().UnixMilli(), sessionID)
	if err != nil {
		return 0, err
	}
	n, _ := res.RowsAffected()
	return int(n), nil
}

// StopRequested reports whether a stop was requested for a run.
func (s *Store) StopRequested(ctx context.Context, runID string) (bool, error) {
	var n int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM run_stop WHERE run_id=?`, runID).Scan(&n); err != nil {
		return false, err
	}
	return n > 0, nil
}

// ClearStop removes any stop request for a run. Finish calls it so a terminal
// run leaves no stop request behind.
func (s *Store) ClearStop(ctx context.Context, runID string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM run_stop WHERE run_id=?`, runID)
	return err
}
