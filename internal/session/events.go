package session

import (
	"context"
	"time"
)

// EventRow is a persisted bus event.
type EventRow struct {
	ID      int64  `json:"id"`
	Session string `json:"session"`
	Type    string `json:"type"`
	Payload string `json:"payload"`
	Ts      int64  `json:"ts"`
}

// AppendEvent persists one event and returns its monotonic id.
func (s *Store) AppendEvent(ctx context.Context, session, typ, payload string) (int64, error) {
	res, err := s.db.ExecContext(ctx,
		`INSERT INTO events(session,type,payload,ts) VALUES(?,?,?,?)`, session, typ, payload, time.Now().UnixMilli())
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

// EventsSince returns persisted events with id > sinceID in id order. A
// non-empty session filters to that session. limit<=0 defaults to 500.
func (s *Store) EventsSince(ctx context.Context, session string, sinceID int64, limit int) ([]EventRow, error) {
	if limit <= 0 {
		limit = 500
	}
	q := `SELECT id,session,type,payload,ts FROM events WHERE id>?`
	args := []any{sinceID}
	if session != "" {
		q += ` AND session=?`
		args = append(args, session)
	}
	q += ` ORDER BY id LIMIT ?`
	args = append(args, limit)
	rows, err := s.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []EventRow
	for rows.Next() {
		var e EventRow
		if err := rows.Scan(&e.ID, &e.Session, &e.Type, &e.Payload, &e.Ts); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// LastEventID returns the highest persisted event id (0 when none).
func (s *Store) LastEventID(ctx context.Context) (int64, error) {
	var id int64
	if err := s.db.QueryRowContext(ctx, `SELECT COALESCE(MAX(id),0) FROM events`).Scan(&id); err != nil {
		return 0, err
	}
	return id, nil
}
