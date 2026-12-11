package session

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

// Question statuses.
const (
	QuestionPending   = "pending"
	QuestionAnswered  = "answered"
	QuestionExpired   = "expired"
	QuestionCancelled = "cancelled"
)

// ErrQuestionNotPending reports that a question could not be answered because
// it is missing, already answered, expired or cancelled.
var ErrQuestionNotPending = errors.New("question is not pending")

const questionTable = `CREATE TABLE IF NOT EXISTS questions (
  id          TEXT PRIMARY KEY,
  session_id  TEXT NOT NULL,
  run_id      TEXT NOT NULL DEFAULT '',
  questions   TEXT NOT NULL,
  status      TEXT NOT NULL,
  created_at  INTEGER NOT NULL,
  expires_at  INTEGER NOT NULL,
  answers     TEXT,
  answered_by TEXT,
  answered_at INTEGER)`

// Question is a persisted ask_user request. Questions and Answers hold the raw
// JSON payloads so the exact shape the model asked for survives a restart.
type Question struct {
	ID         string `json:"id"`
	Session    string `json:"session_id"`
	RunID      string `json:"run_id"`
	Questions  string `json:"questions"`
	Status     string `json:"status"`
	CreatedAt  int64  `json:"created_at"`
	ExpiresAt  int64  `json:"expires_at"`
	Answers    string `json:"answers,omitempty"`
	AnsweredBy string `json:"answered_by,omitempty"`
	AnsweredAt int64  `json:"answered_at"`
}

// CreateQuestion inserts a pending question.
func (s *Store) CreateQuestion(ctx context.Context, q Question) error {
	if q.CreatedAt <= 0 {
		q.CreatedAt = time.Now().UnixMilli()
	}
	status := q.Status
	if status == "" {
		status = QuestionPending
	}
	var answers any
	if q.Answers != "" {
		answers = q.Answers
	}
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO questions(id,session_id,run_id,questions,status,created_at,expires_at,answers,answered_by,answered_at) VALUES(?,?,?,?,?,?,?,?,?,?)`,
		q.ID, q.Session, q.RunID, q.Questions, status, q.CreatedAt, q.ExpiresAt, answers, q.AnsweredBy, q.AnsweredAt)
	return err
}

// ListQuestions returns questions newest first. session limits results when
// non-empty; status filters status when non-empty.
func (s *Store) ListQuestions(ctx context.Context, session, status string, limit int) ([]Question, error) {
	if limit <= 0 {
		limit = 100
	}
	q := `SELECT id,session_id,run_id,questions,status,created_at,expires_at,answers,answered_by,answered_at FROM questions`
	var args []any
	var where []string
	if session != "" {
		where = append(where, "session_id=?")
		args = append(args, session)
	}
	if status != "" {
		where = append(where, "status=?")
		args = append(args, status)
	}
	for i, cond := range where {
		if i == 0 {
			q += " WHERE "
		} else {
			q += " AND "
		}
		q += cond
	}
	q += ` ORDER BY rowid DESC LIMIT ?`
	args = append(args, limit)
	rows, err := s.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Question
	for rows.Next() {
		var item Question
		var answers, answeredBy sql.NullString
		if err := rows.Scan(&item.ID, &item.Session, &item.RunID, &item.Questions, &item.Status,
			&item.CreatedAt, &item.ExpiresAt, &answers, &answeredBy, &item.AnsweredAt); err != nil {
			return nil, err
		}
		item.Answers = answers.String
		item.AnsweredBy = answeredBy.String
		out = append(out, item)
	}
	return out, rows.Err()
}

// GetQuestion returns one question, or (nil, nil) when absent.
func (s *Store) GetQuestion(ctx context.Context, id string) (*Question, error) {
	var item Question
	var answers, answeredBy sql.NullString
	err := s.db.QueryRowContext(ctx,
		`SELECT id,session_id,run_id,questions,status,created_at,expires_at,answers,answered_by,answered_at FROM questions WHERE id=?`, id).
		Scan(&item.ID, &item.Session, &item.RunID, &item.Questions, &item.Status,
			&item.CreatedAt, &item.ExpiresAt, &answers, &answeredBy, &item.AnsweredAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	item.Answers = answers.String
	item.AnsweredBy = answeredBy.String
	return &item, nil
}

// AnswerQuestion records answers for a pending, unexpired question. The
// conditional update makes the first writer the sole winner; it returns
// ErrQuestionNotPending when the row is missing, already decided or expired.
func (s *Store) AnswerQuestion(ctx context.Context, id, answers, by string, now int64) error {
	if now <= 0 {
		now = time.Now().UnixMilli()
	}
	res, err := s.db.ExecContext(ctx,
		`UPDATE questions SET status=?, answers=?, answered_by=?, answered_at=? WHERE id=? AND status=? AND expires_at>?`,
		QuestionAnswered, answers, by, now, id, QuestionPending, now)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n != 1 {
		return ErrQuestionNotPending
	}
	return nil
}

// MarkQuestion moves a question to a terminal non-answer status (expired or
// cancelled) when it is still pending. It returns false when the row was
// already decided.
func (s *Store) MarkQuestion(ctx context.Context, id, status string) (bool, error) {
	if status != QuestionExpired && status != QuestionCancelled {
		return false, errors.New("MarkQuestion accepts only expired or cancelled")
	}
	res, err := s.db.ExecContext(ctx,
		`UPDATE questions SET status=? WHERE id=? AND status=?`, status, id, QuestionPending)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, err
	}
	return n == 1, nil
}

// ExpireStaleQuestions marks pending questions past expires_at as expired and
// returns how many changed.
func (s *Store) ExpireStaleQuestions(ctx context.Context, now int64) (int, error) {
	res, err := s.db.ExecContext(ctx,
		`UPDATE questions SET status=? WHERE status=? AND expires_at<=?`, QuestionExpired, QuestionPending, now)
	if err != nil {
		return 0, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return 0, err
	}
	return int(n), nil
}

// ExpireAllPending marks every pending question expired. Server startup uses it
// because no in-memory tool call can still be waiting after a restart.
func (s *Store) ExpireAllPending(ctx context.Context) (int, error) {
	res, err := s.db.ExecContext(ctx,
		`UPDATE questions SET status=? WHERE status=?`, QuestionExpired, QuestionPending)
	if err != nil {
		return 0, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return 0, err
	}
	return int(n), nil
}
