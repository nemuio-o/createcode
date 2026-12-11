package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/nemuio-o/createcode/internal/activity"
	"github.com/nemuio-o/createcode/internal/agent"
	"github.com/nemuio-o/createcode/internal/agentdef"
	"github.com/nemuio-o/createcode/internal/apiroutes"
	"github.com/nemuio-o/createcode/internal/run"
	"github.com/nemuio-o/createcode/internal/schedule"
	"github.com/nemuio-o/createcode/internal/session"
	"github.com/nemuio-o/createcode/internal/trigger"
)

// registerMonitorRoutes wires the M7 run-monitoring endpoints: run detail,
// audit (tool intents), the admin summary, recovery (unknown runs + reconcile),
// schedules and file triggers.
func (s *server) registerMonitorRoutes(mux *apiroutes.Mux) {
	mux.HandleFunc("/api/v1/runs/{id}/detail", s.runOwnerGuard(s.handleRunDetail))
	mux.HandleFunc("/api/v1/audit", s.handleAudit)
	mux.HandleFunc("/api/v1/admin/summary", s.handleAdminSummary)
	mux.HandleFunc("/api/v1/recovery", s.handleRecovery)
	mux.HandleFunc("/api/v1/schedules", s.handleSchedules)
	mux.HandleFunc("/api/v1/schedules/{id}/cancel", s.scheduleOwnerGuard(s.handleScheduleCancel))
	mux.HandleFunc("/api/v1/triggers", s.handleTriggers)
	mux.HandleFunc("/api/v1/triggers/{name}", s.handleTriggerDelete)
	mux.HandleFunc("/api/v1/sessions/{id}/logs", s.sessionOwnerGuard(s.handleSessionLogs))
	mux.HandleFunc("/api/v1/queue", s.handleQueue)
	mux.HandleFunc("/api/v1/queue/{id}/cancel", s.handleQueueCancel)
	mux.HandleFunc("/api/v1/runs/{id}/stop", s.runOwnerGuard(s.handleRunStop))
	mux.HandleFunc("/api/v1/notifications", s.handleNotifications)
	mux.HandleFunc("/api/v1/notifications/{id}/read", s.notificationOwnerGuard(s.handleNotificationRead))
	mux.HandleFunc("/api/v1/notifications/{id}/resolve", s.notificationOwnerGuard(s.handleNotificationResolve))
	mux.HandleFunc("/api/v1/notifications/{id}/correlate", s.notificationOwnerGuard(s.handleNotificationCorrelation))
	mux.HandleFunc("/api/v1/errors", s.handleErrors)
	mux.HandleFunc("/api/v1/diagnostics/requests", s.handleDiagnosticCapture)
	mux.HandleFunc("/api/v1/trash", s.handleTrash)
	mux.HandleFunc("/api/v1/trash/{id}/restore", s.handleTrashRestore)
	mux.HandleFunc("/api/v1/sessions/archived", s.handleArchivedSessions)
	mux.HandleFunc("/api/v1/purge", s.handlePurge)
	s.registerLifecycleRoutes(mux)
}

// handleTrash lists trashed sessions (GET) or empties the trash permanently
// (DELETE).
func (s *server) handleTrash(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		var list []session.Session
		var err error
		if info, authenticated := authFrom(r.Context()); authenticated && !info.scopes["admin"] {
			list, err = s.st.ListTrashedSessionsForSubject(r.Context(), info.subject)
		} else {
			list, err = s.st.ListTrashedSessions(r.Context())
		}
		if err != nil {
			writeProblem(w, http.StatusInternalServerError, "list failed", err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"items": list})
	case http.MethodDelete:
		if !s.requireAdmin(w, r) {
			return
		}
		n, err := s.st.PurgeTrashed(r.Context())
		if err != nil {
			writeProblem(w, http.StatusInternalServerError, "purge failed", err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"purged": n})
	default:
		writeProblem(w, http.StatusMethodNotAllowed, "method not allowed", "use GET or DELETE")
	}
}

// handleTrashRestore restores a trashed session.
func (s *server) handleTrashRestore(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeProblem(w, http.StatusMethodNotAllowed, "method not allowed", "use POST")
		return
	}
	if !requireIdempotencyKey(w, r) {
		return
	}
	id := r.PathValue("id")
	n, err := s.st.Untrash(r.Context(), id)
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "restore failed", err.Error())
		return
	}
	if n == 0 {
		writeProblem(w, http.StatusNotFound, "not found", "session "+id+" is not trashed")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"id": id, "restored": true})
}

func (s *server) handleArchivedSessions(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeProblem(w, http.StatusMethodNotAllowed, "method not allowed", "use GET")
		return
	}
	var items []session.Session
	var err error
	if info, authenticated := authFrom(r.Context()); authenticated && !info.scopes["admin"] {
		items, err = s.st.ListArchivedSessionsForSubject(r.Context(), info.subject)
	} else {
		items, err = s.st.ListArchivedSessions(r.Context())
	}
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "list failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

// handlePurge permanently deletes sessions not updated within older_than_days.
// It is destructive and requires {"confirm":true}.
func (s *server) handlePurge(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeProblem(w, http.StatusMethodNotAllowed, "method not allowed", "use POST")
		return
	}
	if !requireIdempotencyKey(w, r) {
		return
	}
	if !s.requireAdmin(w, r) {
		return
	}
	var body struct {
		OlderThanDays int  `json:"older_than_days"`
		Confirm       bool `json:"confirm"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeProblem(w, http.StatusBadRequest, "invalid body", "expected JSON")
		return
	}
	if !body.Confirm {
		writeProblem(w, http.StatusBadRequest, "confirmation required", "purge is destructive; pass confirm=true")
		return
	}
	if body.OlderThanDays <= 0 {
		writeProblem(w, http.StatusBadRequest, "older_than_days required", "older_than_days must be > 0")
		return
	}
	before := time.Now().Add(-time.Duration(body.OlderThanDays) * 24 * time.Hour).UnixMilli()
	n, err := s.st.PurgeSessionsBefore(r.Context(), before)
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "purge failed", err.Error())
		return
	}
	s.emit("notice", map[string]any{"kind": "purge", "sessions": n})
	writeJSON(w, http.StatusOK, map[string]any{"purged": n})
}

// handleNotifications lists notifications (?session=&unread=1&limit=).
func (s *server) handleNotifications(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeProblem(w, http.StatusMethodNotAllowed, "method not allowed", "use GET")
		return
	}
	unread := r.URL.Query().Get("unread") == "1" || r.URL.Query().Get("unread") == "true"
	sessionID := r.URL.Query().Get("session")
	if sessionID != "" {
		allowed, err := s.apiSubjectOwnsTemporarySession(r, sessionID)
		if err != nil {
			writeProblem(w, http.StatusInternalServerError, "session unavailable", "temporary session ownership could not be checked")
			return
		}
		if !allowed {
			writeProblem(w, http.StatusNotFound, "not found", "no session "+sessionID)
			return
		}
	}
	settings, _, err := s.st.ReadUISettings(r.Context())
	if err != nil {
		writeProblem(w, 500, "settings unavailable", err.Error())
		return
	}
	info, authenticated := authFrom(r.Context())
	if !authenticated || info.scopes["admin"] {
		if _, err = s.st.PruneReadNotifications(r.Context(), settings.NotificationRetentionDays, time.Now()); err != nil {
			writeProblem(w, 500, "notification cleanup failed", err.Error())
			return
		}
	}
	limit := parseLimit(r.URL.Query().Get("limit"), 100, 500)
	offset := decodeCursor(r.URL.Query().Get("cursor"))
	list, err := s.st.ListNotificationsPage(r.Context(), sessionID, unread, limit, offset)
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "list failed", err.Error())
		return
	}
	pageCount := len(list)
	list, err = s.visibleNotifications(r, list)
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "list failed", "notification ownership could not be checked")
		return
	}
	writeJSON(w, http.StatusOK, pageResponse(list, limit, offset, pageCount))
}

// handleNotificationRead marks one notification read.
func (s *server) handleNotificationRead(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeProblem(w, http.StatusMethodNotAllowed, "method not allowed", "use POST")
		return
	}
	if !requireIdempotencyKey(w, r) {
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeProblem(w, http.StatusBadRequest, "invalid id", "id must be an integer")
		return
	}
	ok, err := s.st.MarkNotificationRead(r.Context(), id)
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "update failed", err.Error())
		return
	}
	if !ok {
		writeProblem(w, http.StatusNotFound, "not found", "no unread notification "+strconv.FormatInt(id, 10))
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"id": id, "read": true})
}

// handleNotificationResolve resolves a run-failure incident without changing
// the notification's read state.
func (s *server) handleNotificationResolve(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeProblem(w, http.StatusMethodNotAllowed, "method not allowed", "use POST")
		return
	}
	if !requireIdempotencyKey(w, r) {
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeProblem(w, http.StatusBadRequest, "invalid id", "id must be an integer")
		return
	}
	found, resolvable, err := s.st.ResolveNotificationIncident(r.Context(), id, time.Now().UnixMilli())
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "update failed", err.Error())
		return
	}
	if !found {
		writeProblem(w, http.StatusNotFound, "not found", "no notification "+strconv.FormatInt(id, 10))
		return
	}
	if !resolvable {
		writeProblem(w, http.StatusConflict, "not resolvable", "notification is not a run-failure incident")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"id": id, "resolved": true})
}

// handleNotificationCorrelation explicitly links or unlinks run-failure
// incident events. It does not infer a shared cause from notification text.
func (s *server) handleNotificationCorrelation(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost && r.Method != http.MethodDelete {
		writeProblem(w, http.StatusMethodNotAllowed, "method not allowed", "use POST to link or DELETE to unlink")
		return
	}
	if !requireIdempotencyKey(w, r) {
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeProblem(w, http.StatusBadRequest, "invalid id", "id must be a positive integer")
		return
	}
	if r.Method == http.MethodDelete {
		found, unlinked, err := s.st.UnlinkNotificationIncident(r.Context(), id)
		if err != nil {
			writeProblem(w, http.StatusInternalServerError, "update failed", "incident correlation could not be removed")
			return
		}
		if !found {
			writeProblem(w, http.StatusNotFound, "not found", "no notification "+strconv.FormatInt(id, 10))
			return
		}
		if !unlinked {
			writeProblem(w, http.StatusConflict, "not linked", "notification has no explicit recurrence link")
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"id": id, "unlinked": true})
		return
	}
	var body struct {
		WithID int64 `json:"with_id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.WithID <= 0 || body.WithID == id {
		writeProblem(w, http.StatusBadRequest, "invalid target", "with_id must name a different notification")
		return
	}
	if !s.authorizeNotification(w, r, strconv.FormatInt(body.WithID, 10)) {
		return
	}
	groupID, found, err := s.st.CorrelateNotificationIncidents(r.Context(), id, body.WithID)
	if err != nil {
		if errors.Is(err, session.ErrNotificationCorrelationInvalid) || errors.Is(err, session.ErrNotificationCorrelationConflict) {
			writeProblem(w, http.StatusConflict, "not linkable", "select distinct run-failure incidents in the same session; separate existing groups must be unlinked first")
			return
		}
		writeProblem(w, http.StatusInternalServerError, "update failed", "incident correlation could not be saved")
		return
	}
	if !found {
		writeProblem(w, http.StatusNotFound, "not found", "one or both notifications do not exist")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"correlation_id": groupID, "linked": true})
}

// handleErrors lists recorded run/session errors (?session=&limit=).
func (s *server) handleErrors(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeProblem(w, http.StatusMethodNotAllowed, "method not allowed", "use GET")
		return
	}
	sessionID := r.URL.Query().Get("session")
	if sessionID != "" {
		allowed, err := s.apiSubjectOwnsTemporarySession(r, sessionID)
		if err != nil {
			writeProblem(w, http.StatusInternalServerError, "session unavailable", "temporary session ownership could not be checked")
			return
		}
		if !allowed {
			writeProblem(w, http.StatusNotFound, "not found", "no session "+sessionID)
			return
		}
	}
	list, err := s.st.ListErrors(r.Context(), sessionID, parseLimit(r.URL.Query().Get("limit"), 100, 500))
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "list failed", err.Error())
		return
	}
	list, err = s.visibleErrors(r, list)
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "list failed", "error ownership could not be checked")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": list})
}

// handleQueue lists queued work items (kind='job' runs awaiting a worker) and
// accepts new ones. Queuing keeps the message durable while the session is
// busy; the drain loop runs it once the session is free.
func (s *server) handleQueue(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodPost {
		s.handleQueueEnqueue(w, r)
		return
	}
	if r.Method != http.MethodGet {
		writeProblem(w, http.StatusMethodNotAllowed, "method not allowed", "use GET or POST")
		return
	}
	if s.ledger == nil {
		writeProblem(w, http.StatusNotImplemented, "queue unavailable", "no run ledger configured")
		return
	}
	jobs, err := s.ledger.ListJobs(r.Context(), run.JobQueued)
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "list failed", err.Error())
		return
	}
	visible := jobs[:0]
	for _, job := range jobs {
		allowed, err := s.apiSubjectOwnsTemporarySession(r, job.SessionID)
		if err != nil {
			writeProblem(w, http.StatusInternalServerError, "list failed", "temporary session ownership could not be checked")
			return
		}
		if allowed {
			visible = append(visible, job)
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": visible})
}

// handleQueueEnqueue accepts a prompt into the work queue without holding the
// session run lock, so the desktop can submit follow-ups while a run is active.
func (s *server) handleQueueEnqueue(w http.ResponseWriter, r *http.Request) {
	if s.ledger == nil {
		writeProblem(w, http.StatusNotImplemented, "queue unavailable", "no run ledger configured")
		return
	}
	var body struct {
		SessionID string `json:"sessionID"`
		Cwd       string `json:"cwd"`
		Prompt    string `json:"prompt"`
		Mode      string `json:"mode"`
		Effort    string `json:"effort"`
		AgentName string `json:"agentName"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeProblem(w, http.StatusBadRequest, "invalid JSON body", "the request body could not be parsed")
		return
	}
	body.SessionID = strings.TrimSpace(body.SessionID)
	if body.SessionID == "" {
		writeProblem(w, http.StatusBadRequest, "session required", "a queued prompt needs a sessionID")
		return
	}
	if strings.TrimSpace(body.Prompt) == "" {
		writeProblem(w, http.StatusBadRequest, "prompt is required", "the prompt is empty")
		return
	}
	if strings.TrimSpace(r.Header.Get("Idempotency-Key")) == "" {
		writeProblem(w, http.StatusBadRequest, "idempotency key required", "POST /api/v1/queue requires an Idempotency-Key header")
		return
	}
	mode := strings.TrimSpace(body.Mode)
	if mode == "" {
		mode = agent.ModePlan
	}
	mode, merr := agent.NormalizeMode(mode)
	if merr != nil {
		writeProblem(w, http.StatusBadRequest, "invalid mode", "mode must be plan or build")
		return
	}
	effort := strings.ToLower(strings.TrimSpace(body.Effort))
	if effort != "" && effort != "low" && effort != "medium" && effort != "high" {
		writeProblem(w, http.StatusBadRequest, "invalid effort", "effort must be empty, low, medium, or high")
		return
	}
	if mode == agent.ModeBuild {
		if s.token == "" || r.Header.Get("Authorization") != "Bearer "+s.token {
			writeProblem(w, http.StatusForbidden, "build mode required", "build mode requires Authorization: Bearer $CREATECODE_TOKEN")
			return
		}
	}
	sess, err := s.st.GetSession(r.Context(), body.SessionID)
	if err != nil {
		writeProblem(w, http.StatusNotFound, "session not found", "the session does not exist")
		return
	}
	owned, err := s.apiSubjectOwnsTemporarySession(r, body.SessionID)
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "queue unavailable", "session ownership could not be checked")
		return
	}
	if !owned {
		writeProblem(w, http.StatusNotFound, "session not found", "the session does not exist")
		return
	}
	if strings.TrimSpace(body.Cwd) == "" {
		body.Cwd = sess.CWD
	}
	if !s.requireWorkspaceSession(w, r, body.Cwd, body.SessionID) {
		return
	}
	if mode == agent.ModeBuild {
		if _, gateErr := s.st.PlanGate(r.Context(), body.SessionID); gateErr != nil {
			writeProblem(w, http.StatusConflict, "plan approval required", gateErr.Error())
			return
		}
	}
	agentName := ""
	if name := strings.TrimSpace(body.AgentName); name != "" {
		selected, err := s.st.GetAgent(r.Context(), name)
		if err != nil {
			writeProblem(w, http.StatusNotFound, "agent not found", "the selected agent does not exist")
			return
		}
		agentName = selected.Name
	}
	jobID, err := s.ledger.EnqueueJobWithAgent(r.Context(), body.SessionID, body.Prompt, mode, body.Cwd, agentName, effort)
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "enqueue failed", "the prompt could not be queued")
		return
	}
	s.emitSession(body.SessionID, "queue", map[string]any{"jobID": jobID, "sessionID": body.SessionID, "status": "queued"})
	writeJSON(w, http.StatusAccepted, map[string]string{"jobID": jobID})
	s.drainQueued()
}

// handleQueueCancel cancels a queued work item (kind='job' run) before a
// worker claims it.
func (s *server) handleQueueCancel(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeProblem(w, http.StatusMethodNotAllowed, "method not allowed", "use POST")
		return
	}
	if s.ledger == nil {
		writeProblem(w, http.StatusNotImplemented, "queue unavailable", "no run ledger configured")
		return
	}
	id := r.PathValue("id")
	if !s.authorizeRun(w, r, id) {
		return
	}
	rn, err := s.ledger.GetRun(r.Context(), id)
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "lookup failed", err.Error())
		return
	}
	if rn == nil {
		writeProblem(w, http.StatusNotFound, "not found", "no job "+id)
		return
	}
	if rn.Kind != run.KindJob {
		writeProblem(w, http.StatusConflict, "not a queued job", "run "+id+" is not a queue job")
		return
	}
	if rn.Status != run.StatusPending {
		writeProblem(w, http.StatusConflict, "not queued", "job "+id+" is "+rn.Status)
		return
	}
	if err := s.ledger.FinishJob(r.Context(), id, run.JobCancelled, "cancelled via API"); err != nil {
		writeProblem(w, http.StatusInternalServerError, "cancel failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"cancelled": id})
}

// handleRunStop signals a running run to stop: it records a durable stop request
// (so a runner in another process polls it) and cancels the in-process run when
// it is local. It is limited to running runs.
func (s *server) handleRunStop(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeProblem(w, http.StatusMethodNotAllowed, "method not allowed", "use POST")
		return
	}
	if s.ledger == nil {
		writeProblem(w, http.StatusNotImplemented, "runs unavailable", "no run ledger configured")
		return
	}
	id := r.PathValue("id")
	if !s.authorizeRun(w, r, id) {
		return
	}
	rn, err := s.ledger.GetRun(r.Context(), id)
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "lookup failed", err.Error())
		return
	}
	if rn == nil {
		writeProblem(w, http.StatusNotFound, "not found", "no run "+id)
		return
	}
	if rn.Status != run.StatusRunning && rn.Status != run.StatusPending {
		writeProblem(w, http.StatusConflict, "not running", "run "+id+" is "+rn.Status)
		return
	}
	if rn.Status == run.StatusPending {
		if err := s.ledger.FinishJob(r.Context(), id, run.JobCancelled, "stopped before it started"); err != nil {
			writeProblem(w, http.StatusInternalServerError, "stop failed", err.Error())
			return
		}
		s.emit("state", map[string]any{"runID": id, "status": "stopped", "live": false})
		writeJSON(w, http.StatusAccepted, map[string]any{"stopping": id, "live": false})
		return
	}
	if err := s.ledger.RequestStop(r.Context(), id); err != nil {
		writeProblem(w, http.StatusInternalServerError, "stop failed", err.Error())
		return
	}
	local := s.live.Cancel(id)
	s.emit("state", map[string]any{"runID": id, "status": "stopping", "live": local})
	writeJSON(w, http.StatusAccepted, map[string]any{"stopping": id, "live": local})
}

// handleRunDetail returns a run with its tool intents, duration and counts.
func (s *server) handleRunDetail(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeProblem(w, http.StatusMethodNotAllowed, "method not allowed", "use GET")
		return
	}
	if s.ledger == nil {
		writeProblem(w, http.StatusNotImplemented, "runs unavailable", "no run ledger configured")
		return
	}
	id := r.PathValue("id")
	d, err := s.ledger.RunDetail(r.Context(), id)
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "lookup failed", err.Error())
		return
	}
	if d == nil {
		writeProblem(w, http.StatusNotFound, "not found", "no run "+id)
		return
	}
	if info, err := s.ledger.ResumeEligibility(r.Context(), id); err == nil {
		if info.Eligible {
			live := s.live
			if live == nil {
				live = run.Live()
			}
			if _, active := live.Active()[id]; active {
				info = run.ResumeInfo{Reason: "active"}
			} else if cwd, werr := runWorkspacePath(r.Context(), s.st, d.Run); werr != nil {
				info = run.ResumeInfo{Reason: "workspace_missing"}
			} else if stat, statErr := os.Stat(cwd); statErr != nil || !stat.IsDir() {
				info = run.ResumeInfo{Reason: "workspace_missing"}
			}
		}
		d.Resume = &info
	}
	if info, err := s.ledger.RetryEligibility(r.Context(), id); err == nil {
		if info.Eligible {
			live := s.live
			if live == nil {
				live = run.Live()
			}
			if _, active := live.Active()[id]; active {
				info = run.RetryInfo{Reason: "active"}
			} else if cwd, werr := runWorkspacePath(r.Context(), s.st, d.Run); werr != nil {
				info = run.RetryInfo{Reason: "workspace_missing"}
			} else if stat, statErr := os.Stat(cwd); statErr != nil || !stat.IsDir() {
				info = run.RetryInfo{Reason: "workspace_missing"}
			}
		}
		d.Retry = &info
	}
	writeJSON(w, http.StatusOK, d)
}

// handleAudit lists recent tool intents, filtered by ?run= or ?session=.
func (s *server) handleAudit(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeProblem(w, http.StatusMethodNotAllowed, "method not allowed", "use GET")
		return
	}
	if s.ledger == nil {
		writeProblem(w, http.StatusNotImplemented, "audit unavailable", "no run ledger configured")
		return
	}
	limit := parseLimit(r.URL.Query().Get("limit"), 100, 500)
	var (
		items any
		err   error
	)
	if runID := r.URL.Query().Get("run"); runID != "" {
		if !s.authorizeRun(w, r, runID) {
			return
		}
		items, err = s.ledger.ListIntentsByRun(r.Context(), runID, limit)
	} else {
		sessionID := r.URL.Query().Get("session")
		if sessionID != "" {
			allowed, checkErr := s.apiSubjectOwnsTemporarySession(r, sessionID)
			if checkErr != nil {
				writeProblem(w, http.StatusInternalServerError, "list failed", "temporary session ownership could not be checked")
				return
			}
			if !allowed {
				writeProblem(w, http.StatusNotFound, "not found", "no session "+sessionID)
				return
			}
		}
		listed, listErr := s.ledger.ListIntents(r.Context(), sessionID, limit)
		if listErr != nil {
			err = listErr
		} else if sessionID == "" {
			visible := listed[:0]
			for _, item := range listed {
				allowed, checkErr := s.apiSubjectOwnsTemporarySession(r, item.SessionID)
				if checkErr != nil {
					writeProblem(w, http.StatusInternalServerError, "list failed", "temporary session ownership could not be checked")
					return
				}
				if allowed {
					visible = append(visible, item)
				}
			}
			items = visible
		} else {
			items = listed
		}
	}
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "list failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

// handleAdminSummary returns aggregated run/intent/tool statistics.
func (s *server) handleAdminSummary(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeProblem(w, http.StatusMethodNotAllowed, "method not allowed", "use GET")
		return
	}
	if !s.requireAdmin(w, r) {
		return
	}
	if s.ledger == nil {
		writeProblem(w, http.StatusNotImplemented, "summary unavailable", "no run ledger configured")
		return
	}
	summary, err := s.ledger.AdminSummary(r.Context())
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "summary failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, summary)
}

// handleRecovery reports runs left in an unknown state (GET) and reconciles
// stale leases/interrupted jobs (POST). Reconciliation never re-runs work.
func (s *server) handleRecovery(w http.ResponseWriter, r *http.Request) {
	if s.ledger == nil {
		writeProblem(w, http.StatusNotImplemented, "recovery unavailable", "no run ledger configured")
		return
	}
	switch r.Method {
	case http.MethodGet:
		unknown, err := s.ledger.ListUnknown(r.Context())
		if err != nil {
			writeProblem(w, http.StatusInternalServerError, "list failed", err.Error())
			return
		}
		if unknown == nil {
			unknown = []run.Unknown{}
		}
		if _, authenticated := authFrom(r.Context()); authenticated {
			visible := unknown[:0]
			for _, item := range unknown {
				allowed, checkErr := s.apiSubjectOwnsTemporarySession(r, item.SessionID)
				if checkErr != nil {
					writeProblem(w, http.StatusInternalServerError, "list failed", "temporary session ownership could not be checked")
					return
				}
				if allowed {
					visible = append(visible, item)
				}
			}
			unknown = visible
		}
		writeJSON(w, http.StatusOK, map[string]any{"items": unknown})
	case http.MethodPost:
		if !s.requireAdmin(w, r) {
			return
		}
		if !requireIdempotencyKey(w, r) {
			return
		}
		res, err := s.ledger.PrepareRecovery(r.Context(), time.Now().UnixMilli())
		if err != nil {
			writeProblem(w, http.StatusInternalServerError, "recovery failed", err.Error())
			return
		}
		s.emit("notice", map[string]any{"kind": "recovery", "runs": res.Runs, "intents": res.Intents, "jobs": res.Jobs})
		writeJSON(w, http.StatusOK, res)
	default:
		writeProblem(w, http.StatusMethodNotAllowed, "method not allowed", "use GET or POST")
	}
}

// handleSchedules lists scheduled prompts (GET, ?status=) or creates one (POST).
// POST body: {session,cwd,prompt,mode,at|run_at}; "at" is a duration or time
// accepted by schedule.ParseAt.
func (s *server) handleSchedules(w http.ResponseWriter, r *http.Request) {
	if s.st == nil {
		writeProblem(w, http.StatusNotImplemented, "schedules unavailable", "no session store configured")
		return
	}
	sch, err := schedule.New(s.st.DB())
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "schedules unavailable", err.Error())
		return
	}
	switch r.Method {
	case http.MethodGet:
		items, err := sch.List(r.Context(), r.URL.Query().Get("status"))
		if err != nil {
			writeProblem(w, http.StatusInternalServerError, "list failed", err.Error())
			return
		}
		if info, authenticated := authFrom(r.Context()); authenticated && !info.scopes["admin"] {
			visible := items[:0]
			for _, item := range items {
				allowed, checkErr := s.temporaryScheduleAccessible(r, item)
				if checkErr != nil {
					writeProblem(w, http.StatusInternalServerError, "list failed", "temporary session ownership could not be checked")
					return
				}
				if allowed {
					visible = append(visible, item)
				}
			}
			items = visible
		}
		writeJSON(w, http.StatusOK, map[string]any{"items": items})
	case http.MethodPost:
		if !requireIdempotencyKey(w, r) {
			return
		}
		var body struct {
			Session    string `json:"session"`
			Cwd        string `json:"cwd"`
			Prompt     string `json:"prompt"`
			Mode       string `json:"mode"`
			Model      string `json:"model"`
			AgentName  string `json:"agentName"`
			At         string `json:"at"`
			RunAt      int64  `json:"run_at"`
			Recurrence string `json:"recurrence"`
			Every      int    `json:"every"`
			Timezone   string `json:"timezone"`
			StopAfter  int    `json:"stopAfter"`
			StopAt     int64  `json:"stopAt"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			writeProblem(w, http.StatusBadRequest, "invalid body", "expected JSON")
			return
		}
		if !s.authorizeScheduledWorkspace(w, r, body.Session, body.Cwd) {
			return
		}
		if body.Prompt == "" {
			writeProblem(w, http.StatusBadRequest, "prompt required", "prompt is required")
			return
		}
		if strings.TrimSpace(body.Model) != "" {
			model, modelErr := normalizeSessionModel(body.Model)
			if modelErr != nil {
				writeProblem(w, http.StatusBadRequest, "invalid model", modelErr.Error())
				return
			}
			body.Model = model
		}
		body.AgentName = strings.TrimSpace(body.AgentName)
		if body.AgentName != "" {
			if _, agentErr := s.st.GetAgent(r.Context(), body.AgentName); agentErr != nil {
				if _, defErr := agentdef.LoadAgent(body.Cwd, body.AgentName); defErr != nil {
					writeProblem(w, http.StatusBadRequest, "agent unavailable", "the selected agent profile could not be loaded")
					return
				}
			}
		}
		mode := body.Mode
		if mode == "" {
			mode = "plan"
		}
		runAt := body.RunAt
		if runAt == 0 && body.At != "" {
			t, perr := schedule.ParseAt(body.At, time.Now())
			if perr != nil {
				writeProblem(w, http.StatusBadRequest, "invalid time", perr.Error())
				return
			}
			runAt = t.UnixMilli()
		}
		if runAt == 0 {
			writeProblem(w, http.StatusBadRequest, "time required", "at or run_at is required")
			return
		}
		id, err := sch.Add(r.Context(), schedule.Item{
			SessionID: body.Session, Cwd: body.Cwd, Prompt: body.Prompt, Mode: mode, Model: body.Model, AgentName: body.AgentName, RunAt: runAt,
			Recurrence: body.Recurrence, Every: body.Every, Timezone: body.Timezone, StopAfter: body.StopAfter, StopAt: body.StopAt,
		})
		if err != nil {
			writeProblem(w, http.StatusBadRequest, "schedule failed", err.Error())
			return
		}
		writeJSON(w, http.StatusCreated, map[string]any{"id": id, "run_at": runAt, "recurrence": body.Recurrence, "every": body.Every, "timezone": body.Timezone, "stopAfter": body.StopAfter, "stopAt": body.StopAt})
	default:
		writeProblem(w, http.StatusMethodNotAllowed, "method not allowed", "use GET or POST")
	}
}

// handleScheduleCancel cancels a pending scheduled prompt.
func (s *server) handleScheduleCancel(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeProblem(w, http.StatusMethodNotAllowed, "method not allowed", "use POST")
		return
	}
	if s.st == nil {
		writeProblem(w, http.StatusNotImplemented, "schedules unavailable", "no session store configured")
		return
	}
	sch, err := schedule.New(s.st.DB())
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "schedules unavailable", err.Error())
		return
	}
	id := r.PathValue("id")
	cancelled, err := sch.CancelPendingOrInterrupted(r.Context(), id)
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "cancel failed", err.Error())
		return
	}
	if !cancelled {
		item, err := sch.Get(r.Context(), id)
		if err != nil {
			writeProblem(w, http.StatusInternalServerError, "cancel failed", err.Error())
			return
		}
		if item == nil {
			writeProblem(w, http.StatusNotFound, "not found", "no schedule "+id)
			return
		}
		if item.Status == "running" {
			writeProblem(w, http.StatusConflict, "schedule already running", "a schedule cannot be cancelled after execution starts")
		} else {
			writeProblem(w, http.StatusConflict, "schedule state changed", "refresh the schedule list before taking another action")
		}
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"id": id, "status": "cancelled"})
}

// handleSessionLogs returns recent activity (runs) for a session as log lines.
func (s *server) handleSessionLogs(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeProblem(w, http.StatusMethodNotAllowed, "method not allowed", "use GET")
		return
	}
	if s.st == nil {
		writeProblem(w, http.StatusNotImplemented, "logs unavailable", "no session store configured")
		return
	}
	entries, err := activity.Collect(r.Context(), s.st, r.PathValue("id"), parseLimit(r.URL.Query().Get("limit"), 50, 500))
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "logs failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": entries})
}

// handleTriggers returns the workspace's file-trigger rules (GET) or replaces
// them (PUT/POST with {"triggers":[...]}).
func (s *server) handleTriggers(w http.ResponseWriter, r *http.Request) {
	root, sessionID, ok := s.resolveTriggerWorkspace(w, r)
	if !ok {
		return
	}
	if captured, ok := r.Context().Value(triggerWorkspaceContextKey{}).(string); ok {
		root = captured
	}
	switch r.Method {
	case http.MethodGet:
		cfg := trigger.Load(root)
		writeJSON(w, http.StatusOK, map[string]any{"items": cfg.Triggers})
	case http.MethodPut, http.MethodPost:
		var cfg trigger.Config
		if err := json.NewDecoder(r.Body).Decode(&cfg); err != nil {
			writeProblem(w, http.StatusBadRequest, "invalid body", "expected JSON {\"triggers\":[...]}")
			return
		}
		if err := validateTriggers(cfg); err != nil {
			writeProblem(w, http.StatusBadRequest, "invalid triggers", err.Error())
			return
		}
		if err := trigger.Save(root, cfg); err != nil {
			writeProblem(w, http.StatusInternalServerError, "save failed", err.Error())
			return
		}
		s.updateTriggerWatcher(root, sessionID, cfg)
		writeJSON(w, http.StatusOK, map[string]any{"items": cfg.Triggers})
	default:
		writeProblem(w, http.StatusMethodNotAllowed, "method not allowed", "use GET, PUT or POST")
	}
}

// handleTriggerDelete removes one file-trigger rule by name.
func (s *server) handleTriggerDelete(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodDelete {
		writeProblem(w, http.StatusMethodNotAllowed, "method not allowed", "use DELETE")
		return
	}
	root, sessionID, ok := s.resolveTriggerWorkspace(w, r)
	if !ok {
		return
	}
	name := r.PathValue("name")
	cfg := trigger.Load(root)
	kept := cfg.Triggers[:0]
	found := false
	for _, t := range cfg.Triggers {
		if t.Name == name {
			found = true
			continue
		}
		kept = append(kept, t)
	}
	if !found {
		writeProblem(w, http.StatusNotFound, "not found", "no trigger "+name)
		return
	}
	if err := trigger.Save(root, trigger.Config{Triggers: kept}); err != nil {
		writeProblem(w, http.StatusInternalServerError, "save failed", err.Error())
		return
	}
	s.updateTriggerWatcher(root, sessionID, trigger.Config{Triggers: kept})
	writeJSON(w, http.StatusOK, map[string]any{"deleted": name})
}

// resolveTriggerWorkspace binds trigger configuration to the selected session's
// workspace. A caller-supplied cwd can only confirm that same workspace; it
// cannot redirect a trigger write or watcher to another directory.
func (s *server) resolveTriggerWorkspace(w http.ResponseWriter, r *http.Request) (string, string, bool) {
	sessionID := strings.TrimSpace(r.URL.Query().Get("sessionID"))
	if sessionID == "" {
		// Keep the legacy API contract for callers that manage only the server's
		// own working directory. Selecting another root always requires a session.
		if strings.TrimSpace(r.URL.Query().Get("cwd")) != "" {
			writeProblem(w, http.StatusBadRequest, "session required", "a session is required when selecting a trigger workspace")
			return "", "", false
		}
		root, err := os.Getwd()
		if err != nil {
			writeProblem(w, http.StatusInternalServerError, "triggers unavailable", err.Error())
			return "", "", false
		}
		if !s.requireWorkspaceSession(w, r, root, "") {
			return "", "", false
		}
		return root, "", true
	}
	sess, err := s.st.GetSession(r.Context(), sessionID)
	if err != nil {
		writeProblem(w, http.StatusNotFound, "session not found", "the selected workspace session is unavailable")
		return "", "", false
	}
	root := strings.TrimSpace(sess.CWD)
	if root == "" {
		writeProblem(w, http.StatusUnprocessableEntity, "workspace required", "file triggers need a session with a workspace")
		return "", "", false
	}
	if requested := strings.TrimSpace(r.URL.Query().Get("cwd")); requested != "" && !sameWorkspacePath(root, requested) {
		writeProblem(w, http.StatusConflict, "workspace session mismatch", "the requested trigger workspace does not match the selected session")
		return "", "", false
	}
	if !s.requireWorkspaceSession(w, r, root, sessionID) {
		return "", "", false
	}
	return root, sessionID, true
}

func validateTriggers(cfg trigger.Config) error {
	seen := map[string]bool{}
	for _, t := range cfg.Triggers {
		if t.Name == "" || t.Glob == "" || t.Prompt == "" {
			return fmt.Errorf("each trigger needs name, glob and prompt")
		}
		if err := trigger.ValidateGlob(t.Glob); err != nil {
			return fmt.Errorf("trigger %q: %w", t.Name, err)
		}
		if seen[t.Name] {
			return fmt.Errorf("duplicate trigger name %q", t.Name)
		}
		seen[t.Name] = true
	}
	return nil
}
