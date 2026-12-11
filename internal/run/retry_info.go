package run

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

var (
	// ErrAlreadyRetried reports that a retry run was already admitted for a
	// source run.
	ErrAlreadyRetried = errors.New("run has already been retried")
	// ErrNotRetryable reports that a source run does not satisfy one of the
	// retry conditions. The wrapped message names the reason code.
	ErrNotRetryable = errors.New("run is not retryable")
)

// RetryInfo reports whether a run can be retried from its failed step and why
// not when it cannot. It is read-only: nothing is written or admitted.
type RetryInfo struct {
	Eligible     bool   `json:"eligible"`
	Reason       string `json:"reason,omitempty"`
	RetriedRunID string `json:"retried_run_id,omitempty"`
	FailedTool   string `json:"failed_tool,omitempty"`
}

// RetryEligibility applies the same conditions as AdmitRetryRun without writing
// anything. Reason codes, in check order: not_agent, already_retried,
// completed, unknown_outcome, not_failed, use_resume, open_intents, newer_run,
// session_busy. An eligible run has Eligible=true and no reason.
func (s *Store) RetryEligibility(ctx context.Context, runID string) (RetryInfo, error) {
	r, err := scanRun(s.db.QueryRowContext(ctx, `SELECT `+runColumns+` FROM run WHERE id=?`, runID))
	if err == sql.ErrNoRows {
		return RetryInfo{}, fmt.Errorf("run %s not found", runID)
	}
	if err != nil {
		return RetryInfo{}, err
	}
	failedTool, err := s.lastFailedTool(ctx, runID)
	if err != nil {
		return RetryInfo{}, err
	}
	if r.Kind != "agent" {
		return RetryInfo{Reason: "not_agent", FailedTool: failedTool}, nil
	}
	var retriedRunID string
	switch err := s.db.QueryRowContext(ctx, `SELECT retried_run_id FROM run_retry WHERE source_run_id=?`, runID).Scan(&retriedRunID); err {
	case nil:
		return RetryInfo{Reason: "already_retried", RetriedRunID: retriedRunID, FailedTool: failedTool}, nil
	case sql.ErrNoRows:
	default:
		return RetryInfo{}, err
	}
	switch r.Status {
	case StatusCompleted:
		return RetryInfo{Reason: "completed", FailedTool: failedTool}, nil
	case StatusRunning, StatusInterrupted:
		return RetryInfo{Reason: "unknown_outcome", FailedTool: failedTool}, nil
	case StatusFailed:
	default:
		return RetryInfo{Reason: "not_failed", FailedTool: failedTool}, nil
	}
	if r.StopReason == "max-turns" && strings.TrimSpace(r.Goal) != "" && strings.TrimSpace(r.DoneCmd) != "" {
		return RetryInfo{Reason: "use_resume", FailedTool: failedTool}, nil
	}
	var openIntents int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM tool_intent WHERE run_id=? AND outcome IS NULL`, runID).Scan(&openIntents); err != nil {
		return RetryInfo{}, err
	}
	if openIntents != 0 {
		return RetryInfo{Reason: "open_intents", FailedTool: failedTool}, nil
	}
	var newer int
	if err := s.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM run WHERE session_id=? AND kind!='job' AND parent_run_id='' AND time_created>?)`, r.SessionID, r.CreatedAt).Scan(&newer); err != nil {
		return RetryInfo{}, err
	}
	if newer != 0 {
		return RetryInfo{Reason: "newer_run", FailedTool: failedTool}, nil
	}
	var busy int
	if err := s.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM run WHERE session_id=? AND status IN (?,?))`, r.SessionID, StatusPending, StatusRunning).Scan(&busy); err != nil {
		return RetryInfo{}, err
	}
	if busy != 0 {
		return RetryInfo{Reason: "session_busy", FailedTool: failedTool}, nil
	}
	return RetryInfo{Eligible: true, FailedTool: failedTool}, nil
}

// lastFailedTool returns the tool name of the most recent intent whose outcome
// is not success, or an empty string when every intent succeeded.
func (s *Store) lastFailedTool(ctx context.Context, runID string) (string, error) {
	return lastFailedTool(ctx, s.db, runID)
}

type queryRower interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

func lastFailedTool(ctx context.Context, q queryRower, runID string) (string, error) {
	var tool string
	err := q.QueryRowContext(ctx, `SELECT tool FROM tool_intent WHERE run_id=? AND (outcome IS NULL OR outcome<>'success')
		ORDER BY started_at DESC, id DESC LIMIT 1`, runID).Scan(&tool)
	if err == sql.ErrNoRows {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	return tool, nil
}

// AdmitRetryRun atomically re-validates that a failed run can be retried and
// admits one new pending agent run in the same session. The new run inherits the
// source agent, mode, workspace and timeout, and records a run_retry row so a
// second retry is rejected.
func (s *Store) AdmitRetryRun(ctx context.Context, sourceRunID, prompt, cwd, mode string) (string, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return "", err
	}
	defer tx.Rollback()

	source, err := scanRun(tx.QueryRowContext(ctx, `SELECT `+runColumns+` FROM run WHERE id=?`, sourceRunID))
	if err == sql.ErrNoRows {
		return "", fmt.Errorf("run %s not found", sourceRunID)
	}
	if err != nil {
		return "", err
	}
	if source.Kind != "agent" {
		return "", notRetryable("not_agent")
	}
	var retriedRunID string
	switch err := tx.QueryRowContext(ctx, `SELECT retried_run_id FROM run_retry WHERE source_run_id=?`, sourceRunID).Scan(&retriedRunID); err {
	case nil:
		return "", ErrAlreadyRetried
	case sql.ErrNoRows:
	default:
		return "", err
	}
	switch source.Status {
	case StatusCompleted:
		return "", notRetryable("completed")
	case StatusRunning, StatusInterrupted:
		return "", notRetryable("unknown_outcome")
	case StatusFailed:
	default:
		return "", notRetryable("not_failed")
	}
	if source.StopReason == "max-turns" && strings.TrimSpace(source.Goal) != "" && strings.TrimSpace(source.DoneCmd) != "" {
		return "", notRetryable("use_resume")
	}
	var openIntents int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM tool_intent WHERE run_id=? AND outcome IS NULL`, sourceRunID).Scan(&openIntents); err != nil {
		return "", err
	}
	if openIntents != 0 {
		return "", notRetryable("open_intents")
	}
	var newer int
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM run WHERE session_id=? AND kind!='job' AND parent_run_id='' AND time_created>?)`, source.SessionID, source.CreatedAt).Scan(&newer); err != nil {
		return "", err
	}
	if newer != 0 {
		return "", notRetryable("newer_run")
	}
	var busy int
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM run WHERE session_id=? AND status IN (?,?))`, source.SessionID, StatusPending, StatusRunning).Scan(&busy); err != nil {
		return "", err
	}
	if busy != 0 {
		return "", notRetryable("session_busy")
	}

	runID := newID("run")
	now := time.Now().UnixMilli()
	if mode == "" {
		mode = source.Mode
	}
	if cwd == "" {
		cwd = source.CWD
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO run(id,session_id,parent_run_id,status,kind,prompt,mode,cwd,agent_name,timeout_ms,time_created,time_updated)
		VALUES(?,?,?,?,?,?,?,?,?,?,?,?)`, runID, source.SessionID, sourceRunID, StatusPending, "agent", prompt, mode, cwd, source.AgentName, source.TimeoutMS, now, now); err != nil {
		return "", err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO run_retry(source_run_id,retried_run_id,created_at) VALUES(?,?,?)`, sourceRunID, runID, now); err != nil {
		return "", err
	}
	if err := tx.Commit(); err != nil {
		return "", err
	}
	return runID, nil
}

type notRetryableError struct{ reason string }

func (e notRetryableError) Error() string { return ErrNotRetryable.Error() + ": " + e.reason }
func (e notRetryableError) Unwrap() error { return ErrNotRetryable }

func notRetryable(reason string) error {
	return notRetryableError{reason: reason}
}

// RetryReason returns the reason code wrapped by an ErrNotRetryable error, or an
// empty string when err carries no reason.
func RetryReason(err error) string {
	var target notRetryableError
	if errors.As(err, &target) {
		return target.reason
	}
	return ""
}
