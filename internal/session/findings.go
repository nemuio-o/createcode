package session

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"time"
)

const (
	NotificationCategoryApproval    = "approval"
	NotificationCategoryRunFailure  = "run_failure"
	NotificationCategoryRunComplete = "run_completion"
	NotificationCategoryRunCancel   = "run_cancellation"
	NotificationSeverityInfo        = "info"
	NotificationSeverityWarning     = "warning"
	NotificationSeverityError       = "error"
	NotificationSeverityCritical    = "critical"
)

// Notification is a user-facing notice recorded for a session (e.g. a completed
// run or an approval request). ReadAt is 0 while unread.
type Notification struct {
	ID            int64  `json:"id"`
	Session       string `json:"session"`
	Type          string `json:"type"`
	Payload       string `json:"payload"`
	CreatedAt     int64  `json:"created_at"`
	ReadAt        int64  `json:"read_at"`
	Category      string `json:"category"`
	Severity      string `json:"severity"`
	IncidentID    string `json:"incident_id"`
	OpenedAt      int64  `json:"opened_at"`
	ResolvedAt    int64  `json:"resolved_at"`
	CorrelationID string `json:"correlation_id,omitempty"`
}

var (
	ErrNotificationCorrelationInvalid  = errors.New("notifications are not eligible for correlation")
	ErrNotificationCorrelationConflict = errors.New("notification correlation groups conflict")
)

// AddNotification records a notification and returns its id.
func (s *Store) AddNotification(ctx context.Context, session, typ, payload string) (int64, error) {
	return s.AddNotificationRecord(ctx, Notification{Session: session, Type: typ, Payload: payload})
}

// AddNotificationRecord records a notification with explicit classification
// and lifecycle metadata. Empty metadata means unknown, not a default severity
// or a resolved incident.
func (s *Store) AddNotificationRecord(ctx context.Context, n Notification) (int64, error) {
	if n.CreatedAt <= 0 {
		n.CreatedAt = time.Now().UnixMilli()
	}
	res, err := s.db.ExecContext(ctx,
		`INSERT INTO notifications(session,type,payload,created_at,category,severity,incident_id,opened_at,resolved_at,correlation_id) VALUES(?,?,?,?,?,?,?,?,?,?)`,
		n.Session, n.Type, n.Payload, n.CreatedAt, n.Category, n.Severity, n.IncidentID, n.OpenedAt, n.ResolvedAt, n.CorrelationID)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

// ListNotifications returns notifications newest first. A non-empty session
// filters to that session; unreadOnly keeps only unread rows.
func (s *Store) ListNotifications(ctx context.Context, session string, unreadOnly bool, limit int) ([]Notification, error) {
	return s.ListNotificationsPage(ctx, session, unreadOnly, limit, 0)
}

func (s *Store) ListNotificationsPage(ctx context.Context, session string, unreadOnly bool, limit, offset int) ([]Notification, error) {
	if limit <= 0 {
		limit = 100
	}
	q := `SELECT id,session,type,payload,created_at,read_at,category,severity,incident_id,opened_at,resolved_at,correlation_id FROM notifications WHERE 1=1`
	var args []any
	if session != "" {
		q += ` AND session=?`
		args = append(args, session)
	}
	if unreadOnly {
		q += ` AND read_at=0`
	}
	q += ` ORDER BY id DESC LIMIT ? OFFSET ?`
	args = append(args, limit, max(offset, 0))
	rows, err := s.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Notification
	for rows.Next() {
		var n Notification
		if err := rows.Scan(&n.ID, &n.Session, &n.Type, &n.Payload, &n.CreatedAt, &n.ReadAt, &n.Category, &n.Severity, &n.IncidentID, &n.OpenedAt, &n.ResolvedAt, &n.CorrelationID); err != nil {
			return nil, err
		}
		out = append(out, n)
	}
	return out, rows.Err()
}

func (s *Store) GetNotification(ctx context.Context, id int64) (*Notification, error) {
	var n Notification
	err := s.db.QueryRowContext(ctx,
		`SELECT id,session,type,payload,created_at,read_at,category,severity,incident_id,opened_at,resolved_at,correlation_id FROM notifications WHERE id=?`, id,
	).Scan(&n.ID, &n.Session, &n.Type, &n.Payload, &n.CreatedAt, &n.ReadAt, &n.Category, &n.Severity, &n.IncidentID, &n.OpenedAt, &n.ResolvedAt, &n.CorrelationID)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &n, nil
}

// CorrelateNotificationIncidents explicitly links two distinct run-failure
// incident IDs within the same session. Duplicate notification rows for either
// incident are updated together. It never derives a group from message text.
func (s *Store) CorrelateNotificationIncidents(ctx context.Context, id, withID int64) (string, bool, error) {
	if id <= 0 || withID <= 0 || id == withID {
		return "", true, ErrNotificationCorrelationInvalid
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return "", false, err
	}
	defer tx.Rollback()

	left, found, err := readIncidentCorrelationRecord(ctx, tx, id)
	if err != nil || !found {
		return "", found, err
	}
	right, found, err := readIncidentCorrelationRecord(ctx, tx, withID)
	if err != nil || !found {
		return "", found, err
	}
	if left.session == "" || left.session != right.session ||
		left.category != NotificationCategoryRunFailure || right.category != NotificationCategoryRunFailure ||
		left.incidentID == "" || right.incidentID == "" || left.incidentID == right.incidentID ||
		left.openedAt <= 0 || right.openedAt <= 0 {
		return "", true, ErrNotificationCorrelationInvalid
	}
	leftGroup, err := incidentCorrelationID(ctx, tx, left.session, left.incidentID)
	if err != nil {
		return "", false, err
	}
	rightGroup, err := incidentCorrelationID(ctx, tx, right.session, right.incidentID)
	if err != nil {
		return "", false, err
	}
	if leftGroup != "" && rightGroup != "" && leftGroup != rightGroup {
		return "", true, ErrNotificationCorrelationConflict
	}
	groupID := leftGroup
	if groupID == "" {
		groupID = rightGroup
	}
	if groupID == "" {
		var raw [16]byte
		if _, err := rand.Read(raw[:]); err != nil {
			return "", false, err
		}
		groupID = "corr:" + hex.EncodeToString(raw[:])
	}
	for _, incidentID := range []string{left.incidentID, right.incidentID} {
		if _, err := tx.ExecContext(ctx,
			`UPDATE notifications SET correlation_id=? WHERE session=? AND category=? AND incident_id=?`,
			groupID, left.session, NotificationCategoryRunFailure, incidentID); err != nil {
			return "", false, err
		}
	}
	if err := tx.Commit(); err != nil {
		return "", false, err
	}
	return groupID, true, nil
}

// UnlinkNotificationIncident removes one run-failure event from its explicit
// recurrence group. Duplicate notification rows for that event stay together.
func (s *Store) UnlinkNotificationIncident(ctx context.Context, id int64) (found, unlinked bool, err error) {
	if id <= 0 {
		return false, false, nil
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return false, false, err
	}
	defer tx.Rollback()
	n, found, err := readIncidentCorrelationRecord(ctx, tx, id)
	if err != nil || !found {
		return found, false, err
	}
	if n.category != NotificationCategoryRunFailure || n.incidentID == "" || n.openedAt <= 0 {
		return true, false, nil
	}
	groupID, err := incidentCorrelationID(ctx, tx, n.session, n.incidentID)
	if err != nil {
		return false, false, err
	}
	if groupID == "" {
		return true, false, nil
	}
	if _, err := tx.ExecContext(ctx,
		`UPDATE notifications SET correlation_id='' WHERE session=? AND category=? AND incident_id=?`,
		n.session, NotificationCategoryRunFailure, n.incidentID); err != nil {
		return false, false, err
	}
	if err := tx.Commit(); err != nil {
		return false, false, err
	}
	return true, true, nil
}

type incidentCorrelationRecord struct {
	session, category, incidentID string
	openedAt                      int64
}

func readIncidentCorrelationRecord(ctx context.Context, tx *sql.Tx, id int64) (incidentCorrelationRecord, bool, error) {
	var record incidentCorrelationRecord
	err := tx.QueryRowContext(ctx,
		`SELECT session,category,incident_id,opened_at FROM notifications WHERE id=?`, id,
	).Scan(&record.session, &record.category, &record.incidentID, &record.openedAt)
	if err == sql.ErrNoRows {
		return incidentCorrelationRecord{}, false, nil
	}
	if err != nil {
		return incidentCorrelationRecord{}, false, err
	}
	return record, true, nil
}

func incidentCorrelationID(ctx context.Context, tx *sql.Tx, sessionID, incidentID string) (string, error) {
	rows, err := tx.QueryContext(ctx,
		`SELECT DISTINCT correlation_id FROM notifications WHERE session=? AND category=? AND incident_id=? AND correlation_id<>''`,
		sessionID, NotificationCategoryRunFailure, incidentID)
	if err != nil {
		return "", err
	}
	defer rows.Close()
	groupID := ""
	for rows.Next() {
		var candidate string
		if err := rows.Scan(&candidate); err != nil {
			return "", err
		}
		if groupID != "" && groupID != candidate {
			return "", ErrNotificationCorrelationConflict
		}
		groupID = candidate
	}
	return groupID, rows.Err()
}

// ResolveNotificationIncident resolves the run-failure incident associated
// with a notification. Approval incidents are resolved only by the approval
// decision/expiry transaction, not by dismissing their notification.
// It returns found=false when the notification is absent and resolvable=false
// when it is not a run-failure incident. Repeated calls are idempotent.
func (s *Store) ResolveNotificationIncident(ctx context.Context, id int64, now int64) (found, resolvable bool, err error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return false, false, err
	}
	defer tx.Rollback()

	var category, incidentID string
	err = tx.QueryRowContext(ctx, `SELECT category,incident_id FROM notifications WHERE id=?`, id).Scan(&category, &incidentID)
	if err == sql.ErrNoRows {
		return false, false, nil
	}
	if err != nil {
		return false, false, err
	}
	if category != NotificationCategoryRunFailure || incidentID == "" {
		return true, false, nil
	}
	if now <= 0 {
		now = time.Now().UnixMilli()
	}
	if _, err := tx.ExecContext(ctx,
		`UPDATE notifications SET resolved_at=? WHERE incident_id=? AND category=? AND resolved_at=0`,
		now, incidentID, NotificationCategoryRunFailure); err != nil {
		return false, false, err
	}
	if err := tx.Commit(); err != nil {
		return false, false, err
	}
	return true, true, nil
}

// MarkNotificationRead marks a notification read, reporting whether the id
// existed and was unread.
func (s *Store) MarkNotificationRead(ctx context.Context, id int64) (bool, error) {
	res, err := s.db.ExecContext(ctx,
		`UPDATE notifications SET read_at=? WHERE id=? AND read_at=0`,
		time.Now().UnixMilli(), id)
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

// DeleteNotification removes one notification, reporting whether it existed.
func (s *Store) DeleteNotification(ctx context.Context, id int64) (bool, error) {
	res, err := s.db.ExecContext(ctx, `DELETE FROM notifications WHERE id=?`, id)
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n == 1, nil
}

// MarkAllNotificationsRead marks every unread notification read, returning the
// number changed.
func (s *Store) MarkAllNotificationsRead(ctx context.Context) (int64, error) {
	res, err := s.db.ExecContext(ctx, `UPDATE notifications SET read_at=? WHERE read_at=0`, time.Now().UnixMilli())
	if err != nil {
		return 0, err
	}
	n, _ := res.RowsAffected()
	return n, nil
}

// ErrorRecord is a recorded run/session error for the errors view.
type ErrorRecord struct {
	ID        int64  `json:"id"`
	Session   string `json:"session"`
	RunID     string `json:"run_id"`
	Message   string `json:"message"`
	CreatedAt int64  `json:"created_at"`
}

// AddError records an error and returns its id.
func (s *Store) AddError(ctx context.Context, session, runID, message string) (int64, error) {
	res, err := s.db.ExecContext(ctx,
		`INSERT INTO errors(session,run_id,message,created_at) VALUES(?,?,?,?)`,
		session, runID, message, time.Now().UnixMilli())
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

// ListErrors returns recorded errors newest first, optionally filtered by
// session.
func (s *Store) ListErrors(ctx context.Context, session string, limit int) ([]ErrorRecord, error) {
	if limit <= 0 {
		limit = 100
	}
	q := `SELECT id,session,run_id,message,created_at FROM errors WHERE 1=1`
	var args []any
	if session != "" {
		q += ` AND session=?`
		args = append(args, session)
	}
	q += ` ORDER BY id DESC LIMIT ?`
	args = append(args, limit)
	rows, err := s.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ErrorRecord
	for rows.Next() {
		var e ErrorRecord
		if err := rows.Scan(&e.ID, &e.Session, &e.RunID, &e.Message, &e.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}
