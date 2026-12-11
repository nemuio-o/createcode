package server

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"

	"github.com/nemuio-o/createcode/internal/gitops"
	"github.com/nemuio-o/createcode/internal/schedule"
	"github.com/nemuio-o/createcode/internal/session"
	"github.com/nemuio-o/createcode/internal/terminal"
)

type workspaceAccessDenial struct {
	status int
	title  string
	detail string
}

func (e *workspaceAccessDenial) Error() string { return e.detail }

func (s *server) requireWorkspaceSession(w http.ResponseWriter, r *http.Request, cwd, sessionID string) bool {
	err := s.checkWorkspaceSession(r.Context(), cwd, sessionID)
	if err == nil {
		return true
	}
	var denial *workspaceAccessDenial
	if errors.As(err, &denial) {
		writeProblem(w, denial.status, denial.title, denial.detail)
		return false
	}
	writeProblem(w, http.StatusInternalServerError, "workspace unavailable", "temporary workspace ownership could not be checked")
	return false
}

func (s *server) checkWorkspaceSession(ctx context.Context, cwd, sessionID string) error {
	if strings.TrimSpace(cwd) == "" {
		return nil
	}
	ownerID, temporary, err := s.st.TemporaryWorkspaceOwner(ctx, cwd)
	if err != nil {
		return &workspaceAccessDenial{http.StatusInternalServerError, "workspace unavailable", "temporary workspace ownership could not be checked"}
	}
	if !temporary {
		return nil
	}
	if strings.TrimSpace(sessionID) == "" || sessionID != ownerID {
		return &workspaceAccessDenial{http.StatusConflict, "workspace session mismatch", "a temporary workspace can only be used by its owning session"}
	}
	isRoot, err := s.st.IsTemporaryWorkspaceRoot(ctx, ownerID, cwd)
	if err != nil {
		return &workspaceAccessDenial{http.StatusInternalServerError, "workspace unavailable", "temporary workspace ownership could not be checked"}
	}
	if !isRoot {
		return &workspaceAccessDenial{http.StatusConflict, "workspace session mismatch", "a temporary session cannot run outside its assigned workspace"}
	}
	if info, authenticated := authFrom(ctx); authenticated {
		subject, err := s.st.TemporaryWorkspaceSubject(ctx, ownerID)
		if err != nil && err != sql.ErrNoRows {
			return &workspaceAccessDenial{http.StatusInternalServerError, "workspace unavailable", "temporary workspace owner could not be checked"}
		}
		if subject != "" && subject == info.subject {
			return nil
		}
		// The server operator may use another subject's temporary workspace,
		// but only through its owning session and inside its root (both
		// checked above). Every such use is written to the audit log.
		if info.operator {
			info.access.record(info.subject, subject, ownerID)
			return nil
		}
		if subject == "" {
			if info.subject != "admin" {
				return &workspaceAccessDenial{http.StatusForbidden, "workspace access denied", "the temporary workspace has no verified API owner"}
			}
			return nil
		}
		return &workspaceAccessDenial{http.StatusForbidden, "workspace access denied", "the API subject does not own this temporary workspace"}
	}
	return nil
}

func (s *server) sessionOwnerGuard(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("id")
		if id == "" {
			id = r.URL.Query().Get("id")
		}
		if id == "" {
			next(w, r)
			return
		}
		allowed, err := s.apiSubjectOwnsTemporarySession(r, id)
		if err != nil {
			writeProblem(w, http.StatusInternalServerError, "session unavailable", "temporary session ownership could not be checked")
			return
		}
		if allowed {
			next(w, r)
			return
		}
		writeProblem(w, http.StatusNotFound, "not found", "no session "+id)
	}
}

func (s *server) authorizeRun(w http.ResponseWriter, r *http.Request, id string) bool {
	if _, authenticated := authFrom(r.Context()); !authenticated || s.ledger == nil {
		return true
	}
	runRecord, err := s.ledger.GetRun(r.Context(), id)
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "run unavailable", "run ownership could not be checked")
		return false
	}
	if runRecord == nil {
		return true
	}
	allowed, err := s.apiSubjectOwnsTemporarySession(r, runRecord.SessionID)
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "run unavailable", "temporary session ownership could not be checked")
		return false
	}
	if !allowed {
		writeProblem(w, http.StatusNotFound, "not found", "no run "+id)
		return false
	}
	return true
}

func (s *server) runOwnerGuard(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !s.authorizeRun(w, r, r.PathValue("id")) {
			return
		}
		next(w, r)
	}
}

func (s *server) authorizeApproval(w http.ResponseWriter, r *http.Request, id string) bool {
	if _, authenticated := authFrom(r.Context()); !authenticated {
		return true
	}
	approvalRecord, err := s.st.GetApproval(r.Context(), id)
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "approval unavailable", "approval ownership could not be checked")
		return false
	}
	if approvalRecord == nil {
		return true
	}
	allowed, err := s.apiSubjectOwnsTemporarySession(r, approvalRecord.Session)
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "approval unavailable", "temporary session ownership could not be checked")
		return false
	}
	if !allowed {
		writeProblem(w, http.StatusNotFound, "not found", "no approval "+id)
		return false
	}
	return true
}

func (s *server) approvalOwnerGuard(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !s.authorizeApproval(w, r, r.PathValue("id")) {
			return
		}
		next(w, r)
	}
}

func (s *server) authorizeNotification(w http.ResponseWriter, r *http.Request, id string) bool {
	if _, authenticated := authFrom(r.Context()); !authenticated {
		return true
	}
	notificationID, err := strconv.ParseInt(id, 10, 64)
	if err != nil {
		writeProblem(w, http.StatusBadRequest, "invalid id", "notification id must be an integer")
		return false
	}
	notification, err := s.st.GetNotification(r.Context(), notificationID)
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "notification unavailable", "notification ownership could not be checked")
		return false
	}
	if notification == nil {
		return true
	}
	allowed, err := s.apiSubjectOwnsTemporarySession(r, notification.Session)
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "notification unavailable", "temporary session ownership could not be checked")
		return false
	}
	if !allowed {
		writeProblem(w, http.StatusNotFound, "not found", "no notification")
		return false
	}
	return true
}

func (s *server) notificationOwnerGuard(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !s.authorizeNotification(w, r, r.PathValue("id")) {
			return
		}
		next(w, r)
	}
}

func (s *server) visibleNotifications(r *http.Request, notifications []session.Notification) ([]session.Notification, error) {
	if _, authenticated := authFrom(r.Context()); !authenticated {
		return notifications, nil
	}
	visible := notifications[:0]
	for _, notification := range notifications {
		allowed, err := s.apiSubjectOwnsTemporarySession(r, notification.Session)
		if err != nil {
			return nil, err
		}
		if allowed {
			visible = append(visible, notification)
		}
	}
	return visible, nil
}

func (s *server) visibleErrors(r *http.Request, records []session.ErrorRecord) ([]session.ErrorRecord, error) {
	if _, authenticated := authFrom(r.Context()); !authenticated {
		return records, nil
	}
	visible := records[:0]
	for _, record := range records {
		allowed, err := s.apiSubjectOwnsTemporarySession(r, record.Session)
		if err != nil {
			return nil, err
		}
		if allowed {
			visible = append(visible, record)
		}
	}
	return visible, nil
}

func (s *server) authorizeSchedule(w http.ResponseWriter, r *http.Request, id string) bool {
	if _, authenticated := authFrom(r.Context()); !authenticated {
		return true
	}
	sch, err := schedule.New(s.st.DB())
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "schedules unavailable", "schedule ownership could not be checked")
		return false
	}
	item, err := sch.Get(r.Context(), id)
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "schedule unavailable", "schedule ownership could not be checked")
		return false
	}
	if item == nil {
		writeProblem(w, http.StatusNotFound, "not found", "no schedule")
		return false
	}
	allowed, err := s.temporaryScheduleAccessible(r, *item)
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "schedule unavailable", "temporary session ownership could not be checked")
		return false
	}
	if !allowed {
		writeProblem(w, http.StatusNotFound, "not found", "no schedule")
		return false
	}
	return true
}

func (s *server) temporaryScheduleAccessible(r *http.Request, item schedule.Item) (bool, error) {
	if strings.TrimSpace(item.Cwd) != "" {
		ownerID, temporary, err := s.st.TemporaryWorkspaceOwner(r.Context(), item.Cwd)
		if err != nil {
			return false, err
		}
		if temporary {
			if item.SessionID != ownerID {
				return false, nil
			}
			return s.apiSubjectOwnsTemporarySession(r, ownerID)
		}
	}
	return s.apiSubjectOwnsTemporarySession(r, item.SessionID)
}

func (s *server) scheduleOwnerGuard(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !s.authorizeSchedule(w, r, r.PathValue("id")) {
			return
		}
		next(w, r)
	}
}

func (s *server) authorizeScheduledWorkspace(w http.ResponseWriter, r *http.Request, sessionID, cwd string) bool {
	if sessionID != "" {
		allowed, err := s.apiSubjectOwnsTemporarySession(r, sessionID)
		if err != nil {
			writeProblem(w, http.StatusInternalServerError, "schedule unavailable", "temporary session ownership could not be checked")
			return false
		}
		if !allowed {
			writeProblem(w, http.StatusNotFound, "not found", "no session "+sessionID)
			return false
		}
		isTemporary, err := s.st.IsTemporarySession(r.Context(), sessionID)
		if err != nil {
			writeProblem(w, http.StatusInternalServerError, "schedule unavailable", "temporary session ownership could not be checked")
			return false
		}
		if isTemporary && strings.TrimSpace(cwd) == "" {
			writeProblem(w, http.StatusConflict, "workspace required", "a temporary-session schedule must retain its workspace path")
			return false
		}
	}
	return s.requireWorkspaceSession(w, r, cwd, sessionID)
}

func (s *server) authorizeIdempotentScheduleRequest(w http.ResponseWriter, r *http.Request, raw []byte) bool {
	var request struct {
		Session string `json:"session"`
		Cwd     string `json:"cwd"`
	}
	if err := json.Unmarshal(raw, &request); err != nil {
		return true
	}
	return s.authorizeScheduledWorkspace(w, r, request.Session, request.Cwd)
}

func (s *server) apiSubjectOwnsTemporarySession(r *http.Request, sessionID string) (bool, error) {
	info, authenticated := authFrom(r.Context())
	if !authenticated {
		return true, nil
	}
	isTemporary, err := s.st.IsTemporarySession(r.Context(), sessionID)
	if err != nil || !isTemporary {
		return err == nil, err
	}
	subject, err := s.st.TemporaryWorkspaceSubject(r.Context(), sessionID)
	if err != nil && err != sql.ErrNoRows {
		return false, err
	}
	if subject != "" && subject == info.subject {
		return true, nil
	}
	if info.operator {
		info.access.record(info.subject, subject, sessionID)
		return true, nil
	}
	if subject == "" {
		return info.scopes["admin"], nil
	}
	return false, nil
}

func (s *server) visibleSessionEvents(r *http.Request, events []session.EventRow) ([]session.EventRow, error) {
	if _, authenticated := authFrom(r.Context()); !authenticated {
		return events, nil
	}
	visible := events[:0]
	for _, event := range events {
		allowed, err := s.apiSubjectOwnsTemporarySession(r, event.Session)
		if err != nil {
			return nil, err
		}
		if allowed {
			visible = append(visible, event)
		}
	}
	return visible, nil
}

func (s *server) authorizeTerminal(w http.ResponseWriter, r *http.Request, id string) bool {
	if _, authenticated := authFrom(r.Context()); !authenticated {
		return true
	}
	state, ok := s.terminals.Get(id)
	if !ok {
		terminalProblem(w, terminal.ErrNotFound)
		return false
	}
	allowed, err := s.temporaryTerminalAccessible(r, state)
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "terminal unavailable", "temporary workspace ownership could not be checked")
		return false
	}
	if !allowed {
		writeProblem(w, http.StatusNotFound, "not found", "no terminal "+id)
		return false
	}
	return true
}

func (s *server) temporaryTerminalAccessible(r *http.Request, state terminal.Terminal) (bool, error) {
	ownerID, temporary, err := s.st.TemporaryWorkspaceOwner(r.Context(), state.CWD)
	if err != nil || !temporary {
		return err == nil, err
	}
	if state.SessionID != ownerID {
		return false, nil
	}
	isRoot, err := s.st.IsTemporaryWorkspaceRoot(r.Context(), ownerID, state.CWD)
	if err != nil || !isRoot {
		return false, err
	}
	return s.apiSubjectOwnsTemporarySession(r, ownerID)
}

func (s *server) authorizeTemporarySessionResult(w http.ResponseWriter, r *http.Request, status int, raw string) bool {
	if status < http.StatusOK || status >= http.StatusMultipleChoices {
		return true
	}
	var result struct {
		ID            string `json:"id"`
		WorkspaceType string `json:"workspaceType"`
	}
	if err := json.Unmarshal([]byte(raw), &result); err != nil {
		writeProblem(w, http.StatusInternalServerError, "operation result unavailable", "the stored session response could not be checked")
		return false
	}
	if result.WorkspaceType != "temporary" || result.ID == "" {
		return true
	}
	info, authenticated := authFrom(r.Context())
	if !authenticated {
		return true
	}
	subject, err := s.st.TemporaryWorkspaceSubject(r.Context(), result.ID)
	if err != nil && err != sql.ErrNoRows {
		writeProblem(w, http.StatusInternalServerError, "operation result unavailable", "the temporary workspace owner could not be checked")
		return false
	}
	if subject != "" && subject == info.subject {
		return true
	}
	if info.operator {
		info.access.record(info.subject, subject, result.ID)
		return true
	}
	if subject == "" {
		if info.subject == "admin" {
			return true
		}
		writeProblem(w, http.StatusForbidden, "workspace access denied", "the temporary workspace has no verified API owner")
		return false
	}
	writeProblem(w, http.StatusForbidden, "workspace access denied", "the API subject does not own this temporary workspace")
	return false
}

func (s *server) authorizeIdempotentWorkspaceRequest(w http.ResponseWriter, r *http.Request, path string, raw []byte) bool {
	var request struct {
		CWD       string `json:"cwd"`
		SessionID string `json:"sessionID"`
	}
	if err := json.Unmarshal(raw, &request); err != nil {
		writeProblem(w, http.StatusBadRequest, "invalid body", "workspace ownership could not be checked")
		return false
	}
	cwd := strings.TrimSpace(request.CWD)
	if cwd == "" && request.SessionID != "" && (path == "/api/v1/terminals" || path == "/api/v1/prompt" || path == "/api/v1/parallel" || path == "/api/v1/teams/run" || strings.HasPrefix(path, "/api/v1/git/")) {
		sess, err := s.st.GetSession(r.Context(), request.SessionID)
		if err == nil {
			isTemporary, checkErr := s.st.IsTemporarySession(r.Context(), request.SessionID)
			if checkErr != nil {
				writeProblem(w, http.StatusInternalServerError, "workspace unavailable", "temporary workspace ownership could not be checked")
				return false
			}
			if isTemporary {
				cwd = sess.CWD
			}
		} else if err != sql.ErrNoRows {
			writeProblem(w, http.StatusInternalServerError, "workspace unavailable", "session ownership could not be checked")
			return false
		}
	}
	if cwd == "" {
		if path == "/api/v1/isolate" {
			// Isolate's omitted cwd uses the process directory, ignoring query cwd.
			cwd, _ = os.Getwd()
		} else {
			cwd = workspaceRoot(r)
		}
	}
	return s.requireWorkspaceSession(w, r, cwd, request.SessionID)
}

// authorizeBackupRead rejects recognized backups and indeterminate SQLite for authenticated
// non-admin subjects. The open, tokenless server remains a trusted local mode.
func (s *server) authorizeBackupRead(w http.ResponseWriter, r *http.Request, data []byte) bool {
	info, authenticated := authFrom(r.Context())
	if !authenticated || info.scopes["admin"] || session.ClassifyDatabaseBackupContent(r.Context(), data) == session.DatabaseBackupUnrelated {
		return true
	}
	writeProblemCode(w, http.StatusForbidden, "insufficient_scope", "database backups require the admin scope")
	return false
}

func (s *server) authorizeBackupDiff(w http.ResponseWriter, r *http.Request, root, revision string) bool {
	info, authenticated := authFrom(r.Context())
	if !authenticated || info.scopes["admin"] {
		return true
	}
	containsBackup, err := gitops.DiffContains(r.Context(), root, revision, func(data []byte) bool {
		return session.ClassifyDatabaseBackupContent(r.Context(), data) != session.DatabaseBackupUnrelated
	})
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "diff check failed", "changed files could not be checked safely")
		return false
	}
	if containsBackup {
		writeProblemCode(w, http.StatusForbidden, "insufficient_scope", "database backups require the admin scope")
		return false
	}
	return true
}

// authorizeBackupStagedDiff protects the committed-to-index side of a staged
// diff. authorizeBackupDiff covers only the index-to-worktree side when the
// revision is empty.
func (s *server) authorizeBackupStagedDiff(w http.ResponseWriter, r *http.Request, root string) bool {
	info, authenticated := authFrom(r.Context())
	if !authenticated || info.scopes["admin"] {
		return true
	}
	containsBackup, err := gitops.DiffContainsStaged(r.Context(), root, func(data []byte) bool {
		return session.ClassifyDatabaseBackupContent(r.Context(), data) != session.DatabaseBackupUnrelated
	})
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "diff check failed", "staged changes could not be checked safely")
		return false
	}
	if containsBackup {
		writeProblemCode(w, http.StatusForbidden, "insufficient_scope", "database backups require the admin scope")
		return false
	}
	return true
}

// crossAccess writes one audit line per request and session when the server
// operator uses a temporary session owned by another API subject (or by no
// verified subject). Lines go to the server log, next to the "api fault" diagnostics,
// and carry the request id so they can be matched to the response.
type crossAccess struct {
	method    string
	path      string
	requestID string
	mu        sync.Mutex
	seen      map[string]bool
}

func newCrossAccess(w http.ResponseWriter, r *http.Request) *crossAccess {
	return &crossAccess{method: r.Method, path: r.URL.Path, requestID: w.Header().Get("X-Request-Id")}
}

// adminAccessLog is replaced in tests to capture audit lines.
var adminAccessLog = log.Printf

func (c *crossAccess) record(admin, owner, sessionID string) {
	method, path, requestID := "", "", ""
	if c != nil {
		c.mu.Lock()
		if c.seen == nil {
			c.seen = map[string]bool{}
		}
		done := c.seen[sessionID]
		c.seen[sessionID] = true
		c.mu.Unlock()
		if done {
			return
		}
		method, path, requestID = c.method, c.path, c.requestID
	}
	if owner == "" {
		owner = "(unverified)"
	}
	adminAccessLog("operator cross-access subject=%q owner=%q session=%q method=%s path=%q requestId=%s", admin, owner, sessionID, method, path, requestID)
}
