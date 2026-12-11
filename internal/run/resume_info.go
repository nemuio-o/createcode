package run

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
)

// ResumeInfo reports whether a run can be resumed like AdmitResumeRun would
// allow, and why not when it cannot. It is a read-only decision: nothing is
// written or admitted.
type ResumeInfo struct {
	Eligible     bool   `json:"eligible"`
	Reason       string `json:"reason,omitempty"`
	ResumedRunID string `json:"resumed_run_id,omitempty"`
}

// ResumeEligibility applies the same conditions as AdmitResumeRun without
// writing anything. Reason codes, in check order: not_agent, no_goal,
// already_resumed, completed, unknown_outcome, not_failed, not_turn_limit,
// open_intents, stopped, session_busy. An eligible run has Eligible=true and
// no reason.
func (s *Store) ResumeEligibility(ctx context.Context, runID string) (ResumeInfo, error) {
	r, err := scanRun(s.db.QueryRowContext(ctx, `SELECT `+runColumns+` FROM run WHERE id=?`, runID))
	if err == sql.ErrNoRows {
		return ResumeInfo{}, fmt.Errorf("run %s not found", runID)
	}
	if err != nil {
		return ResumeInfo{}, err
	}
	if r.Kind != "agent" {
		return ResumeInfo{Reason: "not_agent"}, nil
	}
	if strings.TrimSpace(r.Goal) == "" || strings.TrimSpace(r.DoneCmd) == "" {
		return ResumeInfo{Reason: "no_goal"}, nil
	}
	// A resumed run always reports its child id, even though the child it
	// started is pending or running in the same session.
	var resumedRunID string
	switch err := s.db.QueryRowContext(ctx, `SELECT resumed_run_id FROM run_resume WHERE source_run_id=?`, runID).Scan(&resumedRunID); err {
	case nil:
		return ResumeInfo{Reason: "already_resumed", ResumedRunID: resumedRunID}, nil
	case sql.ErrNoRows:
	default:
		return ResumeInfo{}, err
	}
	switch r.Status {
	case StatusCompleted:
		return ResumeInfo{Reason: "completed"}, nil
	case StatusRunning, StatusInterrupted:
		return ResumeInfo{Reason: "unknown_outcome"}, nil
	case StatusFailed:
	default:
		return ResumeInfo{Reason: "not_failed"}, nil
	}
	if r.StopReason != "max-turns" {
		return ResumeInfo{Reason: "not_turn_limit"}, nil
	}
	var openIntents int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM tool_intent WHERE run_id=? AND outcome IS NULL`, runID).Scan(&openIntents); err != nil {
		return ResumeInfo{}, err
	}
	if openIntents != 0 {
		return ResumeInfo{Reason: "open_intents"}, nil
	}
	var stopped int
	if err := s.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM process_lease WHERE run_id=?) OR EXISTS(SELECT 1 FROM run_stop WHERE run_id=?)`, runID, runID).Scan(&stopped); err != nil {
		return ResumeInfo{}, err
	}
	if stopped != 0 {
		return ResumeInfo{Reason: "stopped"}, nil
	}
	var busy int
	if err := s.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM run WHERE session_id=? AND status IN (?,?))`, r.SessionID, StatusPending, StatusRunning).Scan(&busy); err != nil {
		return ResumeInfo{}, err
	}
	if busy != 0 {
		return ResumeInfo{Reason: "session_busy"}, nil
	}
	return ResumeInfo{Eligible: true}, nil
}
