package session

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"
)

// RewindPlan is the conversation part of a rewind: keep messages up to and
// including MessageSeq and drop everything after it. MessageAt is the target
// message's created_at, used to pick the matching file checkpoints.
type RewindPlan struct {
	SessionID       string
	MessageSeq      int
	MessageAt       int64
	RemovedMessages int
}

// PlanRewind validates that the target message exists and reports what an
// applied rewind would remove without changing any state.
func (s *Store) PlanRewind(ctx context.Context, sessionID string, seq int) (RewindPlan, error) {
	if seq < 0 {
		return RewindPlan{}, ErrMessageNotFound
	}
	var at int64
	err := s.db.QueryRowContext(ctx,
		`SELECT created_at FROM messages WHERE session_id=? AND seq=?`, sessionID, seq).Scan(&at)
	if errors.Is(err, sql.ErrNoRows) {
		return RewindPlan{}, ErrMessageNotFound
	}
	if err != nil {
		return RewindPlan{}, err
	}
	var removed int
	if err := s.db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM messages WHERE session_id=? AND seq>?`, sessionID, seq).Scan(&removed); err != nil {
		return RewindPlan{}, err
	}
	return RewindPlan{SessionID: sessionID, MessageSeq: seq, MessageAt: at, RemovedMessages: removed}, nil
}

// ErrRewindConflict is returned when messages were added or removed between
// planning and applying a rewind, so the plan no longer matches the session.
var ErrRewindConflict = errors.New("session changed since the rewind was planned")

// ApplyRewind drops the messages after plan.MessageSeq, removes compactions
// that summarized the dropped messages, and records a rewind event. It returns
// the number of messages that were actually removed.
func (s *Store) ApplyRewind(ctx context.Context, plan RewindPlan) (int, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	var current int
	if err := tx.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM messages WHERE session_id=? AND seq>?`, plan.SessionID, plan.MessageSeq).Scan(&current); err != nil {
		return 0, err
	}
	if current != plan.RemovedMessages {
		return 0, ErrRewindConflict
	}
	if err := pruneCompactions(ctx, tx, plan.SessionID, plan.MessageSeq); err != nil {
		return 0, err
	}
	res, err := tx.ExecContext(ctx,
		`DELETE FROM messages WHERE session_id=? AND seq>?`, plan.SessionID, plan.MessageSeq)
	if err != nil {
		return 0, err
	}
	n64, _ := res.RowsAffected()
	removed := int(n64)
	now := time.Now().UnixMilli()
	payload, err := json.Marshal(map[string]any{
		"through_seq":      plan.MessageSeq,
		"removed_messages": removed,
		"message_at":       plan.MessageAt,
	})
	if err != nil {
		return 0, err
	}
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO events(session,type,payload,ts) VALUES(?,?,?,?)`,
		plan.SessionID, "rewind", string(payload), now); err != nil {
		return 0, err
	}
	if _, err := tx.ExecContext(ctx,
		`UPDATE sessions SET updated_at=? WHERE id=?`, now, plan.SessionID); err != nil {
		return 0, err
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return removed, nil
}

// pruneCompactions drops compaction summaries that covered messages after the
// rewind target; keeping them would hide the messages that remain.
func pruneCompactions(ctx context.Context, tx *sql.Tx, sessionID string, throughSeq int) error {
	rows, err := tx.QueryContext(ctx,
		`SELECT id,payload FROM events WHERE session=? AND type='compaction'`, sessionID)
	if err != nil {
		return err
	}
	var stale []int64
	for rows.Next() {
		var id int64
		var payload string
		if err := rows.Scan(&id, &payload); err != nil {
			rows.Close()
			return err
		}
		var c Compaction
		if err := json.Unmarshal([]byte(payload), &c); err != nil {
			continue
		}
		if c.ThroughSeq > int64(throughSeq) {
			stale = append(stale, id)
		}
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	rows.Close()
	for _, id := range stale {
		if _, err := tx.ExecContext(ctx, `DELETE FROM events WHERE id=?`, id); err != nil {
			return err
		}
	}
	return nil
}
