package server

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"strings"
	"unicode"
)

const (
	maxRunAuditEvents       = 50
	maxRunAuditPayloadBytes = 64 << 10
	maxRunAuditChecks       = 50
)

type runAuditCheckSummary struct {
	Name         string `json:"name"`
	ExitCode     int    `json:"exit_code"`
	ExpectedExit int    `json:"expected_exit"`
	Passed       bool   `json:"passed"`
	TimedOut     bool   `json:"timed_out,omitempty"`
	DurationMS   int64  `json:"duration_ms"`
}

type runAuditEventSummary struct {
	ID                int64                  `json:"id"`
	Session           string                 `json:"session"`
	Passed            bool                   `json:"passed"`
	Checks            []runAuditCheckSummary `json:"checks"`
	Ts                int64                  `json:"ts"`
	EvidenceAvailable bool                   `json:"evidence_available"`
}

type runAuditResultsResponse struct {
	Items     []runAuditEventSummary `json:"items"`
	Truncated bool                   `json:"truncated"`
}

type runAuditEventPayload struct {
	Passed bool                `json:"passed"`
	Checks []runAuditCheckData `json:"checks"`
}

type runAuditCheckData struct {
	Name         string `json:"name"`
	ExitCode     int    `json:"exit_code"`
	ExpectedExit int    `json:"expected_exit"`
	Passed       bool   `json:"passed"`
	TimedOut     bool   `json:"timed_out"`
	DurationMS   int64  `json:"duration_ms"`
}

// handleRunAudits returns bounded, redacted completion-audit summaries for an
// explicitly selected session. Command lines and captured output are excluded.
func (s *server) handleRunAudits(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeProblem(w, http.StatusMethodNotAllowed, "method not allowed", "use GET")
		return
	}
	sessionID := strings.TrimSpace(r.URL.Query().Get("session"))
	if sessionID == "" {
		writeProblem(w, http.StatusBadRequest, "session required", "select a session to read its completion-audit results")
		return
	}
	if _, err := s.st.GetSession(r.Context(), sessionID); err != nil {
		if err == sql.ErrNoRows {
			writeProblem(w, http.StatusNotFound, "not found", "no session "+sessionID)
			return
		}
		writeProblem(w, http.StatusInternalServerError, "audit results unavailable", "session could not be read")
		return
	}
	allowed, err := s.apiSubjectOwnsTemporarySession(r, sessionID)
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "audit results unavailable", "temporary session ownership could not be checked")
		return
	}
	if !allowed {
		writeProblem(w, http.StatusNotFound, "not found", "no session "+sessionID)
		return
	}
	limit := parseLimit(r.URL.Query().Get("limit"), 20, maxRunAuditEvents)
	rows, err := s.st.DB().QueryContext(r.Context(), `
		SELECT id,
		       CASE WHEN length(CAST(payload AS BLOB)) <= ? THEN payload ELSE '' END,
		       length(CAST(payload AS BLOB)) > ?, ts
		FROM events
		WHERE session = ? AND type = 'audit'
		ORDER BY id DESC
		LIMIT ?`, maxRunAuditPayloadBytes, maxRunAuditPayloadBytes, sessionID, limit+1)
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "audit results unavailable", "completion-audit records could not be read")
		return
	}
	defer rows.Close()
	items := make([]runAuditEventSummary, 0, limit)
	truncated := false
	for rows.Next() {
		var id, ts int64
		var payload string
		var oversized bool
		if err := rows.Scan(&id, &payload, &oversized, &ts); err != nil {
			writeProblem(w, http.StatusInternalServerError, "audit results unavailable", "completion-audit records could not be decoded")
			return
		}
		if len(items) == limit {
			truncated = true
			break
		}
		item := runAuditEventSummary{ID: id, Session: sessionID, Ts: ts, Checks: []runAuditCheckSummary{}, EvidenceAvailable: false}
		if !oversized && ts > 0 {
			var recorded runAuditEventPayload
			if json.Unmarshal([]byte(payload), &recorded) == nil && validRunAuditPayload(recorded) {
				item.Passed = recorded.Passed
				item.EvidenceAvailable = true
				for _, check := range recorded.Checks {
					item.Checks = append(item.Checks, runAuditCheckSummary{
						Name: sanitizeAuditLabel(check.Name, maxRunAuditLabelChars), ExitCode: check.ExitCode,
						ExpectedExit: check.ExpectedExit, Passed: check.Passed,
						TimedOut: check.TimedOut, DurationMS: check.DurationMS,
					})
				}
			}
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		writeProblem(w, http.StatusInternalServerError, "audit results unavailable", "completion-audit records could not be read")
		return
	}
	writeJSON(w, http.StatusOK, runAuditResultsResponse{Items: items, Truncated: truncated})
}

func validRunAuditPayload(payload runAuditEventPayload) bool {
	if len(payload.Checks) == 0 || len(payload.Checks) > maxRunAuditChecks {
		return false
	}
	allPassed := true
	for _, check := range payload.Checks {
		if sanitizeAuditLabel(check.Name, maxRunAuditLabelChars) == "" || check.DurationMS < 0 {
			return false
		}
		allPassed = allPassed && check.Passed
	}
	return payload.Passed == allPassed
}

const maxRunAuditLabelChars = 160

func sanitizeAuditLabel(value string, max int) string {
	cleaned := make([]rune, 0, len(value))
	for _, character := range value {
		if unicode.IsControl(character) {
			cleaned = append(cleaned, ' ')
			continue
		}
		cleaned = append(cleaned, character)
	}
	value = strings.Join(strings.Fields(string(cleaned)), " ")
	characters := []rune(value)
	if len(characters) <= max {
		return value
	}
	return string(characters[:max])
}
