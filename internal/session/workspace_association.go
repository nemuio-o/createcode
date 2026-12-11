package session

import (
	"context"
	"database/sql"
)

func (s *Store) GetProjectAssociation(ctx context.Context, sessionID string) (string, bool, error) {
	var path string
	err := s.db.QueryRowContext(ctx, `SELECT project_path FROM session_project_associations WHERE session_id=?`, sessionID).Scan(&path)
	if err == sql.ErrNoRows {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	return path, true, nil
}

func (s *Store) SetProjectAssociation(ctx context.Context, sessionID, projectPath string) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO session_project_associations(session_id,project_path) VALUES(?,?) ON CONFLICT(session_id) DO UPDATE SET project_path=excluded.project_path`, sessionID, projectPath)
	return err
}

func (s *Store) DeleteProjectAssociation(ctx context.Context, sessionID string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM session_project_associations WHERE session_id=?`, sessionID)
	return err
}
