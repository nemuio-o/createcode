package session

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

// Plan statuses recorded for a session plan.
const (
	PlanStatusDraft            = "draft"
	PlanStatusAwaitingApproval = "awaiting_approval"
	PlanStatusApproved         = "approved"
	PlanStatusRejected         = "rejected"
	PlanStatusSuperseded       = "superseded"
)

// Plan decisions recorded in the append-only plan event log.
const (
	PlanDecisionSubmit    = "submit"
	PlanDecisionApprove   = "approve"
	PlanDecisionRevise    = "revise"
	PlanDecisionReject    = "reject"
	PlanDecisionSupersede = "supersede"
)

// Errors returned by the plan store.
var (
	ErrPlanNotFound            = errors.New("no plan has been submitted for this session")
	ErrPlanAlreadyApproved     = errors.New("the plan is already approved")
	ErrPlanNotAwaitingApproval = errors.New("the plan is not awaiting approval")
)

// PlanKindContract marks a submitted plan: it needs explicit approval, gates
// build mode, and its Files list limits which files edit without a prompt.
// The update_plan checklist is the advisory kind and is never stored here.
const PlanKindContract = "contract"

// Plan is one version of a session's implementation plan.
type Plan struct {
	SessionID        string      `json:"session_id"`
	Kind             string      `json:"kind"`
	Version          int         `json:"version"`
	Summary          string      `json:"summary"`
	Steps            []string    `json:"steps"`
	Files            []string    `json:"files"`
	Verification     []string    `json:"verification"`
	Status           string      `json:"status"`
	Comment          string      `json:"comment"`
	Decision         string      `json:"decision"`
	DecidedBy        string      `json:"decided_by"`
	CreatedAt        int64       `json:"created_at"`
	UpdatedAt        int64       `json:"updated_at"`
	DecidedAt        int64       `json:"decided_at"`
	ApprovedAfterSeq int64       `json:"-"`
	History          []PlanEvent `json:"history,omitempty"`
}

// PlanEvent is an append-only record of a plan submission or decision.
type PlanEvent struct {
	ID        int64  `json:"id"`
	SessionID string `json:"session_id"`
	Version   int    `json:"version"`
	Decision  string `json:"decision"`
	Status    string `json:"status"`
	Comment   string `json:"comment"`
	Actor     string `json:"actor"`
	At        int64  `json:"at"`
}

// PlanInput is the content submitted by the submit_plan tool.
type PlanInput struct {
	Summary      string
	Steps        []string
	Files        []string
	Verification []string
}

// PlanGateError reports why build mode cannot proceed with the current plan.
type PlanGateError struct {
	Plan   *Plan
	Reason string
}

func (e *PlanGateError) Error() string {
	if e == nil || e.Plan == nil {
		return "plan approval is required; 承認してください"
	}
	p := e.Plan
	switch p.Status {
	case PlanStatusAwaitingApproval:
		return fmt.Sprintf("plan v%d is awaiting approval; 承認してください (createcode plan approve %s)", p.Version, p.SessionID)
	case PlanStatusRejected:
		return fmt.Sprintf("plan v%d was rejected; re-submit the plan before running build mode (承認してください)", p.Version)
	case PlanStatusSuperseded:
		return fmt.Sprintf("plan v%d approval expired after a new user message; submit the plan again (承認してください)", p.Version)
	case PlanStatusDraft:
		return fmt.Sprintf("plan v%d is a draft; submit and approve it before running build mode (承認してください)", p.Version)
	default:
		return fmt.Sprintf("plan v%d is %s; 承認してください", p.Version, p.Status)
	}
}

// SubmitPlan persists a new plan version in awaiting_approval state and appends
// the matching event. The caller supplies the acting identity for the record.
func (s *Store) SubmitPlan(ctx context.Context, sessionID string, in PlanInput, actor string) (*Plan, error) {
	sessionID = strings.TrimSpace(sessionID)
	if sessionID == "" {
		return nil, errors.New("plan session is required")
	}
	summary := strings.TrimSpace(in.Summary)
	if summary == "" {
		return nil, errors.New("plan summary is required")
	}
	steps, err := cleanPlanList(in.Steps)
	if err != nil {
		return nil, fmt.Errorf("plan steps: %w", err)
	}
	if len(steps) == 0 {
		return nil, errors.New("plan needs at least one step")
	}
	files, err := cleanPlanList(in.Files)
	if err != nil {
		return nil, fmt.Errorf("plan files: %w", err)
	}
	verification, err := cleanPlanList(in.Verification)
	if err != nil {
		return nil, fmt.Errorf("plan verification: %w", err)
	}
	stepsJSON, _ := json.Marshal(steps)
	filesJSON, _ := json.Marshal(files)
	verificationJSON, _ := json.Marshal(verification)
	now := time.Now().UnixMilli()
	if actor = strings.TrimSpace(actor); actor == "" {
		actor = "agent"
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	var version int
	if err := tx.QueryRowContext(ctx, `SELECT COALESCE(MAX(version),0)+1 FROM session_plans WHERE session_id=?`, sessionID).Scan(&version); err != nil {
		return nil, err
	}
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO session_plans(session_id,version,summary,steps,files,verification,status,comment,decision,decided_by,created_at,updated_at,decided_at,approved_after_seq)
		 VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,0)`,
		sessionID, version, summary, string(stepsJSON), string(filesJSON), string(verificationJSON),
		PlanStatusAwaitingApproval, "", PlanDecisionSubmit, actor, now, now, 0); err != nil {
		return nil, err
	}
	if err := recordPlanEvent(ctx, tx, sessionID, version, PlanDecisionSubmit, PlanStatusAwaitingApproval, "", actor, now); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return s.GetPlan(ctx, sessionID)
}

// GetPlan returns the newest plan version for a session, or (nil, nil) when the
// session has never submitted one. An approved plan is superseded as soon as a
// user message newer than the approval exists.
func (s *Store) GetPlan(ctx context.Context, sessionID string) (*Plan, error) {
	return s.getPlan(ctx, sessionID, true)
}

func (s *Store) getPlan(ctx context.Context, sessionID string, reconcile bool) (*Plan, error) {
	var (
		p                    Plan
		steps, files, verify string
		approvedAfterSeq     int64
	)
	err := s.db.QueryRowContext(ctx,
		`SELECT session_id,version,summary,steps,files,verification,status,comment,decision,decided_by,created_at,updated_at,decided_at,approved_after_seq
		 FROM session_plans WHERE session_id=? ORDER BY version DESC LIMIT 1`, sessionID).
		Scan(&p.SessionID, &p.Version, &p.Summary, &steps, &files, &verify, &p.Status, &p.Comment, &p.Decision, &p.DecidedBy, &p.CreatedAt, &p.UpdatedAt, &p.DecidedAt, &approvedAfterSeq)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	p.ApprovedAfterSeq = approvedAfterSeq
	p.Kind = PlanKindContract
	if err := decodePlanList(steps, &p.Steps); err != nil {
		return nil, fmt.Errorf("decode plan steps: %w", err)
	}
	if err := decodePlanList(files, &p.Files); err != nil {
		return nil, fmt.Errorf("decode plan files: %w", err)
	}
	if err := decodePlanList(verify, &p.Verification); err != nil {
		return nil, fmt.Errorf("decode plan verification: %w", err)
	}
	if reconcile && p.Status == PlanStatusApproved {
		marker, err := s.userMessageMarker(ctx, sessionID)
		if err != nil {
			return nil, err
		}
		if marker > p.ApprovedAfterSeq {
			if err := s.supersedePlan(ctx, p.SessionID, p.Version, "system"); err != nil {
				return nil, err
			}
			return s.getPlan(ctx, sessionID, false)
		}
	}
	events, err := s.PlanEvents(ctx, sessionID, p.Version)
	if err != nil {
		return nil, err
	}
	p.History = events
	return &p, nil
}

// PlanEvents returns the append-only events for one plan version in order.
func (s *Store) PlanEvents(ctx context.Context, sessionID string, version int) ([]PlanEvent, error) {
	q := `SELECT id,session_id,version,decision,status,comment,actor,ts FROM session_plan_events WHERE session_id=?`
	args := []any{sessionID}
	if version > 0 {
		q += ` AND version=?`
		args = append(args, version)
	}
	q += ` ORDER BY id`
	rows, err := s.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []PlanEvent
	for rows.Next() {
		var e PlanEvent
		if err := rows.Scan(&e.ID, &e.SessionID, &e.Version, &e.Decision, &e.Status, &e.Comment, &e.Actor, &e.At); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// PlanGate returns the approved plan for build mode, or a PlanGateError when
// the current plan is not approved. A session without a plan is allowed.
func (s *Store) PlanGate(ctx context.Context, sessionID string) (*Plan, error) {
	p, err := s.GetPlan(ctx, sessionID)
	if err != nil || p == nil {
		return nil, err
	}
	if p.Status == PlanStatusApproved {
		return p, nil
	}
	return p, &PlanGateError{Plan: p, Reason: p.Status}
}

// PlanPromptConstraint renders an approved plan as build-mode system guidance,
// capped at max runes.
func PlanPromptConstraint(p *Plan, max int) string {
	if p == nil || p.Status != PlanStatusApproved {
		return ""
	}
	if max <= 0 {
		max = 2000
	}
	var b strings.Builder
	fmt.Fprintf(&b, "Approved plan v%d", p.Version)
	if strings.TrimSpace(p.DecidedBy) != "" {
		fmt.Fprintf(&b, " (approved by %s)", p.DecidedBy)
	}
	b.WriteString(":\n")
	if s := strings.TrimSpace(p.Summary); s != "" {
		fmt.Fprintf(&b, "Summary: %s\n", s)
	}
	if len(p.Steps) > 0 {
		b.WriteString("Steps:\n")
		for i, step := range p.Steps {
			fmt.Fprintf(&b, "%d. %s\n", i+1, step)
		}
	}
	if len(p.Files) > 0 {
		b.WriteString("Files:\n")
		for _, file := range p.Files {
			fmt.Fprintf(&b, "- %s\n", file)
		}
	}
	if len(p.Verification) > 0 {
		b.WriteString("Verification:\n")
		for _, check := range p.Verification {
			fmt.Fprintf(&b, "- %s\n", check)
		}
	}
	if len(p.Files) > 0 {
		b.WriteString("This is a contract: these files are the approved scope. An edit to any other file stops for user approval, so finish inside the scope or explain why the scope must grow.")
	} else {
		b.WriteString("This is a contract: follow these steps. The plan names no files, so file edits are not limited by it.")
	}
	text := b.String()
	runes := []rune(text)
	if len(runes) <= max {
		return text
	}
	if max <= 1 {
		return string(runes[:max])
	}
	return string(runes[:max-1]) + "…"
}

// DecidePlan records approve, revise, or reject for the newest plan version.
func (s *Store) DecidePlan(ctx context.Context, sessionID, decision, comment, actor string) (*Plan, error) {
	decision = strings.ToLower(strings.TrimSpace(decision))
	switch decision {
	case PlanDecisionApprove, PlanDecisionRevise, PlanDecisionReject:
	default:
		return nil, fmt.Errorf("unknown plan decision %q (want approve, revise, or reject)", decision)
	}
	comment = strings.TrimSpace(comment)
	if actor = strings.TrimSpace(actor); actor == "" {
		actor = "cli"
	}
	p, err := s.GetPlan(ctx, sessionID)
	if err != nil {
		return nil, err
	}
	if p == nil {
		return nil, ErrPlanNotFound
	}
	now := time.Now().UnixMilli()
	switch decision {
	case PlanDecisionApprove:
		if p.Status == PlanStatusApproved {
			return nil, ErrPlanAlreadyApproved
		}
		if p.Status != PlanStatusAwaitingApproval {
			return nil, ErrPlanNotAwaitingApproval
		}
		marker, err := s.userMessageMarker(ctx, sessionID)
		if err != nil {
			return nil, err
		}
		tx, err := s.db.BeginTx(ctx, nil)
		if err != nil {
			return nil, err
		}
		defer tx.Rollback()
		res, err := tx.ExecContext(ctx,
			`UPDATE session_plans SET status=?,decision=?,comment=?,decided_by=?,updated_at=?,decided_at=?,approved_after_seq=?
			 WHERE session_id=? AND version=? AND status=?`,
			PlanStatusApproved, PlanDecisionApprove, comment, actor, now, now, marker,
			sessionID, p.Version, PlanStatusAwaitingApproval)
		if err != nil {
			return nil, err
		}
		if n, _ := res.RowsAffected(); n != 1 {
			return nil, ErrPlanAlreadyApproved
		}
		if err := recordPlanEvent(ctx, tx, sessionID, p.Version, PlanDecisionApprove, PlanStatusApproved, comment, actor, now); err != nil {
			return nil, err
		}
		if err := tx.Commit(); err != nil {
			return nil, err
		}
	case PlanDecisionRevise:
		if p.Status != PlanStatusAwaitingApproval && p.Status != PlanStatusApproved {
			return nil, ErrPlanNotAwaitingApproval
		}
		tx, err := s.db.BeginTx(ctx, nil)
		if err != nil {
			return nil, err
		}
		defer tx.Rollback()
		var version int
		if err := tx.QueryRowContext(ctx, `SELECT COALESCE(MAX(version),0)+1 FROM session_plans WHERE session_id=?`, sessionID).Scan(&version); err != nil {
			return nil, err
		}
		stepsJSON, _ := json.Marshal(p.Steps)
		filesJSON, _ := json.Marshal(p.Files)
		verifyJSON, _ := json.Marshal(p.Verification)
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO session_plans(session_id,version,summary,steps,files,verification,status,comment,decision,decided_by,created_at,updated_at,decided_at,approved_after_seq)
			 VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,0)`,
			sessionID, version, p.Summary, string(stepsJSON), string(filesJSON), string(verifyJSON),
			PlanStatusDraft, comment, PlanDecisionRevise, actor, now, now, now); err != nil {
			return nil, err
		}
		if _, err := tx.ExecContext(ctx,
			`UPDATE session_plans SET status=?,updated_at=? WHERE session_id=? AND version=?`,
			PlanStatusSuperseded, now, sessionID, p.Version); err != nil {
			return nil, err
		}
		if err := recordPlanEvent(ctx, tx, sessionID, version, PlanDecisionRevise, PlanStatusDraft, comment, actor, now); err != nil {
			return nil, err
		}
		if err := tx.Commit(); err != nil {
			return nil, err
		}
	case PlanDecisionReject:
		if p.Status != PlanStatusAwaitingApproval {
			return nil, ErrPlanNotAwaitingApproval
		}
		tx, err := s.db.BeginTx(ctx, nil)
		if err != nil {
			return nil, err
		}
		defer tx.Rollback()
		if _, err := tx.ExecContext(ctx,
			`UPDATE session_plans SET status=?,decision=?,comment=?,decided_by=?,updated_at=?,decided_at=?
			 WHERE session_id=? AND version=?`,
			PlanStatusRejected, PlanDecisionReject, comment, actor, now, now, sessionID, p.Version); err != nil {
			return nil, err
		}
		if err := recordPlanEvent(ctx, tx, sessionID, p.Version, PlanDecisionReject, PlanStatusRejected, comment, actor, now); err != nil {
			return nil, err
		}
		if err := tx.Commit(); err != nil {
			return nil, err
		}
	}
	return s.GetPlan(ctx, sessionID)
}

func (s *Store) supersedePlan(ctx context.Context, sessionID string, version int, actor string) error {
	now := time.Now().UnixMilli()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	res, err := tx.ExecContext(ctx,
		`UPDATE session_plans SET status=?,decision=?,decided_by=?,updated_at=?,decided_at=?
		 WHERE session_id=? AND version=? AND status=?`,
		PlanStatusSuperseded, PlanDecisionSupersede, actor, now, now, sessionID, version, PlanStatusApproved)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 1 {
		if err := recordPlanEvent(ctx, tx, sessionID, version, PlanDecisionSupersede, PlanStatusSuperseded, "", actor, now); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// userMessageMarker is the next sequence number a user message would receive.
// Comparing it with the marker stored at approval detects a new user message
// even when the approval happened before the first message (seq 0).
func (s *Store) userMessageMarker(ctx context.Context, sessionID string) (int64, error) {
	var marker int64
	if err := s.db.QueryRowContext(ctx,
		`SELECT COALESCE(MAX(seq)+1,0) FROM messages WHERE session_id=? AND role=?`,
		sessionID, "user").Scan(&marker); err != nil {
		return 0, err
	}
	return marker, nil
}

func recordPlanEvent(ctx context.Context, tx *sql.Tx, sessionID string, version int, decision, status, comment, actor string, at int64) error {
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO session_plan_events(session_id,version,decision,status,comment,actor,ts) VALUES(?,?,?,?,?,?,?)`,
		sessionID, version, decision, status, comment, actor, at); err != nil {
		return err
	}
	payload, err := json.Marshal(PlanEvent{SessionID: sessionID, Version: version, Decision: decision, Status: status, Comment: comment, Actor: actor, At: at})
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO events(session,type,payload,ts) VALUES(?,?,?,?)`, sessionID, "plan_event", string(payload), at)
	return err
}

func cleanPlanList(values []string) ([]string, error) {
	out := make([]string, 0, len(values))
	seen := map[string]bool{}
	for i, value := range values {
		value = strings.TrimSpace(value)
		if value == "" {
			return nil, fmt.Errorf("item %d is empty", i)
		}
		if seen[value] {
			continue
		}
		seen[value] = true
		out = append(out, value)
	}
	if out == nil {
		out = []string{}
	}
	return out, nil
}

func decodePlanList(raw string, dst *[]string) error {
	if strings.TrimSpace(raw) == "" {
		*dst = []string{}
		return nil
	}
	if err := json.Unmarshal([]byte(raw), dst); err != nil {
		return err
	}
	if *dst == nil {
		*dst = []string{}
	}
	return nil
}
