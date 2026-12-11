package session

import (
	"context"
	"database/sql"
	"time"
)

// Approval statuses.
const (
	ApprovalPending  = "pending"
	ApprovalApproved = "approved"
	ApprovalDenied   = "denied"
	ApprovalExpired  = "expired"
)

// Approval is a persisted approval request for a side-effecting tool call.
type Approval struct {
	ID          string `json:"id"`
	RunID       string `json:"run_id"`
	Session     string `json:"session"`
	Tool        string `json:"tool"`
	Args        string `json:"args"`
	Status      string `json:"status"`
	ReasonCode  string `json:"reason_code"`
	RequestedAt int64  `json:"requested_at"`
	ExpiresAt   int64  `json:"expires_at"`
	DecidedBy   string `json:"decided_by"`
	DecidedAt   int64  `json:"decided_at"`
}

// CreateApproval inserts a pending approval.
func (s *Store) CreateApproval(ctx context.Context, a Approval) error {
	if a.RequestedAt <= 0 {
		a.RequestedAt = time.Now().UnixMilli()
	}
	status := a.Status
	if status == "" {
		status = ApprovalPending
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	_, err = tx.ExecContext(ctx,
		`INSERT INTO approvals(id,run_id,session,tool,args,status,reason_code,requested_at,expires_at,decided_by,decided_at) VALUES(?,?,?,?,?,?,?,?,?,?,?)`,
		a.ID, a.RunID, a.Session, a.Tool, a.Args, status, a.ReasonCode, a.RequestedAt, a.ExpiresAt, a.DecidedBy, a.DecidedAt)
	if err != nil {
		return err
	}
	if status == ApprovalPending {
		if _, err = tx.ExecContext(ctx, `INSERT INTO notifications(session,type,payload,created_at,category,severity,incident_id,opened_at) VALUES(?,?,?,?,?,?,?,?)`,
			a.Session, "approval", "Approval requested: "+a.Tool, a.RequestedAt, NotificationCategoryApproval, NotificationSeverityWarning, approvalIncidentID(a.ID), a.RequestedAt); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// GetApproval returns one approval, or (nil, nil) when absent.
func (s *Store) GetApproval(ctx context.Context, id string) (*Approval, error) {
	var a Approval
	err := s.db.QueryRowContext(ctx,
		`SELECT id,run_id,session,tool,args,status,reason_code,requested_at,expires_at,decided_by,decided_at FROM approvals WHERE id=?`, id).
		Scan(&a.ID, &a.RunID, &a.Session, &a.Tool, &a.Args, &a.Status, &a.ReasonCode, &a.RequestedAt, &a.ExpiresAt, &a.DecidedBy, &a.DecidedAt)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &a, nil
}

// DecideApproval records a decision for a pending, unexpired approval. It
// returns decided=false when the approval is missing, already decided (rejecting
// a double decision), or expired — the conditional update makes one consumer the
// sole winner.
func (s *Store) DecideApproval(ctx context.Context, id, decision, by string, now int64) (bool, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	res, err := tx.ExecContext(ctx,
		`UPDATE approvals SET status=?, decided_by=?, decided_at=? WHERE id=? AND status=? AND (expires_at=0 OR expires_at>=?)`,
		decision, by, now, id, ApprovalPending, now)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, err
	}
	if n != 1 {
		return false, nil
	}
	if _, err := tx.ExecContext(ctx,
		`UPDATE notifications SET resolved_at=? WHERE incident_id=? AND category=? AND resolved_at=0`,
		now, approvalIncidentID(id), NotificationCategoryApproval); err != nil {
		return false, err
	}
	if err := tx.Commit(); err != nil {
		return false, err
	}
	return true, nil
}

// ListApprovals returns approvals (status filter when non-empty) newest first.
func (s *Store) ListApprovals(ctx context.Context, status string, limit int) ([]Approval, error) {
	if limit <= 0 {
		limit = 100
	}
	q := `SELECT id,run_id,session,tool,args,status,reason_code,requested_at,expires_at,decided_by,decided_at FROM approvals`
	var args []any
	if status != "" {
		q += ` WHERE status=?`
		args = append(args, status)
	}
	q += ` ORDER BY rowid DESC LIMIT ?`
	args = append(args, limit)
	rows, err := s.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Approval
	for rows.Next() {
		var a Approval
		if err := rows.Scan(&a.ID, &a.RunID, &a.Session, &a.Tool, &a.Args, &a.Status, &a.ReasonCode, &a.RequestedAt, &a.ExpiresAt, &a.DecidedBy, &a.DecidedAt); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// ExpireApprovals marks pending approvals past their expiry as expired.
func (s *Store) ExpireApprovals(ctx context.Context, now int64) (int, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	rows, err := tx.QueryContext(ctx,
		`SELECT id FROM approvals WHERE status=? AND expires_at>0 AND expires_at<?`, ApprovalPending, now)
	if err != nil {
		return 0, err
	}
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return 0, err
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return 0, err
	}
	if err := rows.Close(); err != nil {
		return 0, err
	}
	if len(ids) == 0 {
		return 0, tx.Commit()
	}
	res, err := tx.ExecContext(ctx,
		`UPDATE approvals SET status=?, decided_at=? WHERE status=? AND expires_at>0 AND expires_at<?`,
		ApprovalExpired, now, ApprovalPending, now)
	if err != nil {
		return 0, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return 0, err
	}
	for _, id := range ids {
		if _, err := tx.ExecContext(ctx,
			`UPDATE notifications SET resolved_at=? WHERE incident_id=? AND category=? AND resolved_at=0`,
			now, approvalIncidentID(id), NotificationCategoryApproval); err != nil {
			return 0, err
		}
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return int(n), nil
}

// ExpirePendingApprovalsForRun closes any approval requests that can no longer
// be acted on because their owning Run was cancelled. The conditional update
// lets a concurrent user decision remain the sole winner.
func (s *Store) ExpirePendingApprovalsForRun(ctx context.Context, runID string, now int64) (int, error) {
	if runID == "" {
		return 0, nil
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	rows, err := tx.QueryContext(ctx, `SELECT id FROM approvals WHERE run_id=? AND status=?`, runID, ApprovalPending)
	if err != nil {
		return 0, err
	}
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return 0, err
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return 0, err
	}
	if err := rows.Close(); err != nil {
		return 0, err
	}
	if len(ids) == 0 {
		return 0, tx.Commit()
	}
	res, err := tx.ExecContext(ctx,
		`UPDATE approvals SET status=?, decided_at=? WHERE run_id=? AND status=?`,
		ApprovalExpired, now, runID, ApprovalPending)
	if err != nil {
		return 0, err
	}
	count, err := res.RowsAffected()
	if err != nil {
		return 0, err
	}
	for _, id := range ids {
		if _, err := tx.ExecContext(ctx,
			`UPDATE notifications SET resolved_at=? WHERE incident_id=? AND category=? AND resolved_at=0`,
			now, approvalIncidentID(id), NotificationCategoryApproval); err != nil {
			return 0, err
		}
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return int(count), nil
}

func approvalIncidentID(id string) string { return "approval:" + id }
