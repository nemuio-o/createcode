package run

import (
	"context"
	"time"
)

func (s *Store) RequestStop(ctx context.Context, runID string) error {
	_, err := s.db.ExecContext(ctx,
		`INSERT OR REPLACE INTO run_stop(run_id,requested_at) VALUES(?,?)`,
		runID, time.Now().UnixMilli())
	return err
}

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

func (s *Store) StopRequested(ctx context.Context, runID string) (bool, error) {
	var n int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM run_stop WHERE run_id=?`, runID).Scan(&n); err != nil {
		return false, err
	}
	return n > 0, nil
}

func (s *Store) ClearStop(ctx context.Context, runID string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM run_stop WHERE run_id=?`, runID)
	return err
}
