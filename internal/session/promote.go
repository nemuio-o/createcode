package session

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

var ErrNotTemporarySession = errors.New("session is not a temporary session")

// PromoteTemporarySession switches a temporary session to a project workspace.
// The sessions.cwd update also refreshes the search index project_path through
// the search_session_update trigger. The temporary ownership row and any
// project association row are removed in the same transaction.
func (s *Store) PromoteTemporarySession(ctx context.Context, sessionID, projectPath string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	var temporary int
	if err := tx.QueryRowContext(ctx, `SELECT 1 FROM temporary_session_operations WHERE session_id=?`, sessionID).Scan(&temporary); errors.Is(err, sql.ErrNoRows) {
		return ErrNotTemporarySession
	} else if err != nil {
		return err
	}
	// A run can have started while the files were copied. Its folder must stay.
	if err := refuseActiveTx(ctx, tx, []string{sessionID}); err != nil {
		return err
	}
	res, err := tx.ExecContext(ctx, `UPDATE sessions SET cwd=?, updated_at=? WHERE id=?`, projectPath, time.Now().UnixMilli(), sessionID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrSessionNotFound
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM temporary_session_operations WHERE session_id=?`, sessionID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM session_project_associations WHERE session_id=?`, sessionID); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) IsTrashed(ctx context.Context, sessionID string) (bool, error) {
	var exists int
	err := s.db.QueryRowContext(ctx, `SELECT 1 FROM trashed_sessions WHERE session_id=?`, sessionID).Scan(&exists)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return err == nil, err
}
