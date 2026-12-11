// Package schedule stores one-shot and recurring scheduled prompts.
package schedule

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"fmt"
	"time"
	_ "time/tzdata"
)

// ClaimLease is how long a claimed schedule may go without a heartbeat before
// another process treats the outcome as unknown.
const ClaimLease = 90 * time.Second

type Item struct {
	ID         string
	SessionID  string
	Cwd        string
	Prompt     string
	Mode       string
	Model      string
	AgentName  string
	RunAt      int64
	Status     string
	Recurrence string
	Every      int
	Timezone   string
	StopAfter  int
	StopAt     int64
	Occurrence int
}

type Store struct{ db *sql.DB }

func New(db *sql.DB) (*Store, error) {
	const schema = `
CREATE TABLE IF NOT EXISTS schedules (
  id         TEXT PRIMARY KEY,
  session_id TEXT NOT NULL DEFAULT '',
  cwd        TEXT NOT NULL DEFAULT '',
  prompt     TEXT NOT NULL,
  mode       TEXT NOT NULL DEFAULT 'plan',
  model      TEXT NOT NULL DEFAULT '',
  agent_name TEXT NOT NULL DEFAULT '',
  run_at     INTEGER NOT NULL,
  status     TEXT NOT NULL DEFAULT 'pending',
  created_at INTEGER NOT NULL,
  recurrence TEXT NOT NULL DEFAULT '',
  every_n INTEGER NOT NULL DEFAULT 1,
  timezone TEXT NOT NULL DEFAULT 'UTC',
  stop_after INTEGER NOT NULL DEFAULT 0,
  stop_at INTEGER NOT NULL DEFAULT 0,
  occurrence INTEGER NOT NULL DEFAULT 0,
  claim_owner TEXT NOT NULL DEFAULT '',
  claimed_at INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX IF NOT EXISTS schedules_status_runat_idx ON schedules(status, run_at);
`
	if _, err := db.Exec(schema); err != nil {
		return nil, err
	}
	for name, definition := range map[string]string{
		"recurrence": "TEXT NOT NULL DEFAULT ''", "every_n": "INTEGER NOT NULL DEFAULT 1",
		"model": "TEXT NOT NULL DEFAULT ''", "agent_name": "TEXT NOT NULL DEFAULT ''",
		"timezone": "TEXT NOT NULL DEFAULT 'UTC'", "stop_after": "INTEGER NOT NULL DEFAULT 0",
		"stop_at": "INTEGER NOT NULL DEFAULT 0", "occurrence": "INTEGER NOT NULL DEFAULT 0",
		"claim_owner": "TEXT NOT NULL DEFAULT ''", "claimed_at": "INTEGER NOT NULL DEFAULT 0",
	} {
		if err := ensureColumn(db, name, definition); err != nil {
			return nil, err
		}
	}
	return &Store{db: db}, nil
}

func ensureColumn(db *sql.DB, name, definition string) error {
	rows, err := db.Query(`PRAGMA table_info(schedules)`)
	if err != nil {
		return err
	}
	exists := false
	for rows.Next() {
		var cid, notnull, pk int
		var column, kind string
		var defaultValue any
		if err := rows.Scan(&cid, &column, &kind, &notnull, &defaultValue, &pk); err != nil {
			rows.Close()
			return err
		}
		if column == name {
			exists = true
		}
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	rows.Close()
	if exists {
		return nil
	}
	_, err = db.Exec(`ALTER TABLE schedules ADD COLUMN ` + name + ` ` + definition)
	return err
}

func validateRecurrence(item *Item) error {
	if item.Recurrence == "" {
		item.Every = 1
		item.Timezone = "UTC"
		item.StopAfter, item.StopAt, item.Occurrence = 0, 0, 0
		return nil
	}
	if item.Recurrence != "daily" && item.Recurrence != "weekly" && item.Recurrence != "monthly" {
		return fmt.Errorf("recurrence must be daily, weekly, or monthly")
	}
	if item.Every < 1 || item.Every > 30 {
		return fmt.Errorf("recurrence interval must be between 1 and 30")
	}
	if item.Timezone == "" {
		item.Timezone = "UTC"
	}
	if _, err := time.LoadLocation(item.Timezone); err != nil {
		return fmt.Errorf("invalid recurrence timezone")
	}
	if (item.StopAfter > 0) == (item.StopAt > 0) {
		return fmt.Errorf("set exactly one recurrence stop condition: stopAfter or stopAt")
	}
	if item.StopAfter > 10000 || (item.StopAfter > 0 && item.StopAfter < 2) {
		return fmt.Errorf("stopAfter must be between 2 and 10000 occurrences")
	}
	if item.StopAt > 0 && item.StopAt <= item.RunAt {
		return fmt.Errorf("recurrence stopAt must be later than the first run")
	}
	return nil
}

func nextRun(item Item) (time.Time, error) {
	loc, err := time.LoadLocation(item.Timezone)
	if err != nil {
		return time.Time{}, fmt.Errorf("invalid recurrence timezone")
	}
	current := time.UnixMilli(item.RunAt).In(loc)
	if item.Recurrence == "monthly" {
		first := time.Date(current.Year(), current.Month()+time.Month(item.Every), 1, current.Hour(), current.Minute(), current.Second(), current.Nanosecond(), loc)
		lastDay := time.Date(first.Year(), first.Month()+1, 0, current.Hour(), current.Minute(), current.Second(), current.Nanosecond(), loc).Day()
		day := current.Day()
		if day > lastDay {
			day = lastDay
		}
		return time.Date(first.Year(), first.Month(), day, current.Hour(), current.Minute(), current.Second(), current.Nanosecond(), loc), nil
	}
	days := item.Every
	if item.Recurrence == "weekly" {
		days *= 7
	}
	return current.AddDate(0, 0, days), nil
}

func newID() string {
	b := make([]byte, 6)
	_, _ = rand.Read(b)
	return "sch_" + hex.EncodeToString(b)
}

func (s *Store) Add(ctx context.Context, item Item) (string, error) {
	if err := validateRecurrence(&item); err != nil {
		return "", err
	}
	id := newID()
	if item.Mode == "" {
		item.Mode = "plan"
	}
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO schedules(id,session_id,cwd,prompt,mode,model,agent_name,run_at,status,created_at,recurrence,every_n,timezone,stop_after,stop_at,occurrence) VALUES(?,?,?,?,?,?,?,?,'pending',?,?,?,?,?,?,0)`,
		id, item.SessionID, item.Cwd, item.Prompt, item.Mode, item.Model, item.AgentName, item.RunAt, time.Now().UnixMilli(), item.Recurrence, item.Every, item.Timezone, item.StopAfter, item.StopAt)
	return id, err
}

func (s *Store) scan(query string, args ...any) ([]Item, error) {
	rows, err := s.db.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Item
	for rows.Next() {
		var it Item
		if err := rows.Scan(&it.ID, &it.SessionID, &it.Cwd, &it.Prompt, &it.Mode, &it.Model, &it.AgentName, &it.RunAt, &it.Status, &it.Recurrence, &it.Every, &it.Timezone, &it.StopAfter, &it.StopAt, &it.Occurrence); err != nil {
			return nil, err
		}
		out = append(out, it)
	}
	return out, rows.Err()
}

func (s *Store) List(ctx context.Context, status string) ([]Item, error) {
	if status == "" {
		return s.scan(`SELECT id,session_id,cwd,prompt,mode,model,agent_name,run_at,status,recurrence,every_n,timezone,stop_after,stop_at,occurrence FROM schedules ORDER BY run_at`)
	}
	if status == "active" {
		return s.scan(`SELECT id,session_id,cwd,prompt,mode,model,agent_name,run_at,status,recurrence,every_n,timezone,stop_after,stop_at,occurrence FROM schedules WHERE status IN ('pending','running','interrupted_unknown') ORDER BY run_at`)
	}
	return s.scan(`SELECT id,session_id,cwd,prompt,mode,model,agent_name,run_at,status,recurrence,every_n,timezone,stop_after,stop_at,occurrence FROM schedules WHERE status=? ORDER BY run_at`, status)
}

func (s *Store) Get(ctx context.Context, id string) (*Item, error) {
	var item Item
	err := s.db.QueryRowContext(ctx,
		`SELECT id,session_id,cwd,prompt,mode,model,agent_name,run_at,status,recurrence,every_n,timezone,stop_after,stop_at,occurrence FROM schedules WHERE id=?`, id,
	).Scan(&item.ID, &item.SessionID, &item.Cwd, &item.Prompt, &item.Mode, &item.Model, &item.AgentName, &item.RunAt, &item.Status, &item.Recurrence, &item.Every, &item.Timezone, &item.StopAfter, &item.StopAt, &item.Occurrence)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &item, nil
}

func (s *Store) Due(ctx context.Context, now int64) ([]Item, error) {
	return s.scan(`SELECT id,session_id,cwd,prompt,mode,model,agent_name,run_at,status,recurrence,every_n,timezone,stop_after,stop_at,occurrence FROM schedules
		WHERE status='pending' AND run_at <= ? ORDER BY run_at`, now)
}

// Claim atomically marks due pending items as 'running' and returns those this
// caller won. Concurrent callers (e.g. a ticker and run-due) cannot double-run.
func (s *Store) Claim(ctx context.Context, now int64) ([]Item, error) {
	return s.ClaimOwned(ctx, now, "")
}

func (s *Store) ClaimOwned(ctx context.Context, now int64, owner string) ([]Item, error) {
	due, err := s.Due(ctx, now)
	if err != nil {
		return nil, err
	}
	var claimed []Item
	for _, it := range due {
		res, err := s.db.ExecContext(ctx, `UPDATE schedules SET status='running',claim_owner=?,claimed_at=? WHERE id=? AND status='pending'`, owner, now, it.ID)
		if err != nil {
			return claimed, err
		}
		if n, _ := res.RowsAffected(); n == 1 {
			claimed = append(claimed, it)
		}
	}
	return claimed, nil
}

func (s *Store) HeartbeatClaims(ctx context.Context, owner string, now int64) error {
	if owner == "" {
		return nil
	}
	_, err := s.db.ExecContext(ctx, `UPDATE schedules SET claimed_at=? WHERE status='running' AND claim_owner=?`, now, owner)
	return err
}

func (s *Store) MarkStaleClaims(ctx context.Context, staleBefore int64) (int64, error) {
	res, err := s.db.ExecContext(ctx, `UPDATE schedules SET status='interrupted_unknown',claim_owner='',claimed_at=0 WHERE status='running' AND claimed_at < ?`, staleBefore)
	if err != nil {
		return 0, err
	}
	n, err := res.RowsAffected()
	return n, err
}

func (s *Store) SetStatus(ctx context.Context, id, status string) error {
	return s.setStatus(ctx, id, status, "", false)
}

func (s *Store) SetStatusOwned(ctx context.Context, id, status, owner string) error {
	return s.setStatus(ctx, id, status, owner, true)
}

func (s *Store) setStatus(ctx context.Context, id, status, owner string, requireOwner bool) error {
	if status != "done" || id == "" {
		query := `UPDATE schedules SET status=?,claim_owner='',claimed_at=0 WHERE id=?`
		args := []any{status, id}
		if requireOwner {
			query += ` AND status='running' AND claim_owner=?`
			args = append(args, owner)
		}
		_, err := s.db.ExecContext(ctx, query, args...)
		return err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var item Item
	var claimOwner string
	err = tx.QueryRowContext(ctx, `SELECT id,session_id,cwd,prompt,mode,model,agent_name,run_at,status,recurrence,every_n,timezone,stop_after,stop_at,occurrence,claim_owner FROM schedules WHERE id=?`, id).
		Scan(&item.ID, &item.SessionID, &item.Cwd, &item.Prompt, &item.Mode, &item.Model, &item.AgentName, &item.RunAt, &item.Status, &item.Recurrence, &item.Every, &item.Timezone, &item.StopAfter, &item.StopAt, &item.Occurrence, &claimOwner)
	if err == sql.ErrNoRows {
		return nil
	}
	if err != nil {
		return err
	}
	if item.Status != "running" || (requireOwner && claimOwner != owner) {
		return nil
	}
	update := func(query string, args ...any) error {
		if requireOwner {
			query += ` AND status='running' AND claim_owner=?`
			args = append(args, owner)
		}
		res, err := tx.ExecContext(ctx, query, args...)
		if err != nil {
			return err
		}
		if requireOwner {
			if count, err := res.RowsAffected(); err != nil {
				return err
			} else if count == 0 {
				return nil
			}
		}
		return nil
	}
	if item.Recurrence == "" {
		if err := update(`UPDATE schedules SET status='done',claim_owner='',claimed_at=0 WHERE id=?`, id); err != nil {
			return err
		}
		return tx.Commit()
	}
	occurrence := item.Occurrence + 1
	if item.StopAfter > 0 && occurrence >= item.StopAfter {
		if err := update(`UPDATE schedules SET status='done',occurrence=?,claim_owner='',claimed_at=0 WHERE id=?`, occurrence, id); err != nil {
			return err
		}
		return tx.Commit()
	}
	next, err := nextRun(item)
	if err != nil {
		return err
	}
	now := time.Now().UnixMilli()
	for skipped := 0; next.UnixMilli() <= now && skipped < 10000; skipped++ {
		item.RunAt = next.UnixMilli()
		next, err = nextRun(item)
		if err != nil {
			return err
		}
	}
	if next.UnixMilli() <= now || (item.StopAt > 0 && next.UnixMilli() > item.StopAt) {
		err = update(`UPDATE schedules SET status='done',occurrence=?,claim_owner='',claimed_at=0 WHERE id=?`, occurrence, id)
	} else {
		err = update(`UPDATE schedules SET status='pending',run_at=?,occurrence=?,claim_owner='',claimed_at=0 WHERE id=?`, next.UnixMilli(), occurrence, id)
	}
	if err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) Cancel(ctx context.Context, id string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM schedules WHERE id=?`, id)
	return err
}

func (s *Store) CancelPendingOrInterrupted(ctx context.Context, id string) (bool, error) {
	res, err := s.db.ExecContext(ctx, `DELETE FROM schedules WHERE id=? AND status IN ('pending','interrupted_unknown')`, id)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n == 1, err
}

// ParseAt accepts RFC3339, "2006-01-02T15:04[:05]", "2006-01-02 15:04", or a Go
// duration relative to now ("+10m", "90s").
func ParseAt(s string, now time.Time) (time.Time, error) {
	if len(s) > 0 && (s[0] == '+' || isDuration(s)) {
		if d, err := time.ParseDuration(trimPlus(s)); err == nil {
			return now.Add(d), nil
		}
	}
	for _, layout := range []string{time.RFC3339, "2006-01-02T15:04:05", "2006-01-02T15:04", "2006-01-02 15:04"} {
		if t, err := time.ParseInLocation(layout, s, now.Location()); err == nil {
			return t, nil
		}
	}
	if d, err := time.ParseDuration(s); err == nil {
		return now.Add(d), nil
	}
	return time.Time{}, &ParseError{s}
}

// ParseError reports an unparseable time.
type ParseError struct{ Input string }

func (e *ParseError) Error() string { return "unrecognized time: " + e.Input }

func trimPlus(s string) string {
	if len(s) > 0 && s[0] == '+' {
		return s[1:]
	}
	return s
}

func isDuration(s string) bool {
	for _, r := range s {
		if r >= '0' && r <= '9' {
			continue
		}
		if r == 'h' || r == 'm' || r == 's' || r == '.' || r == 'u' || r == 'n' {
			return true
		}
		return false
	}
	return false
}
