package server

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/nemuio-o/createcode/internal/run"
	"github.com/nemuio-o/createcode/internal/terminal"
)

func terminalProblem(w http.ResponseWriter, err error) {
	status := http.StatusBadRequest
	if errors.Is(err, terminal.ErrInputOutcomeUnknown) {
		status = http.StatusServiceUnavailable
	} else if errors.Is(err, terminal.ErrNotFound) {
		status = http.StatusNotFound
	}
	writeProblem(w, status, "terminal request failed", err.Error())
}

func decodeTerminalRequest(w http.ResponseWriter, r *http.Request, value any) bool {
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 32<<10))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(value); err != nil {
		writeProblem(w, 400, "invalid terminal request", err.Error())
		return false
	}
	return true
}

func (s *server) handleTerminals(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		items := s.terminals.List(r.URL.Query().Get("cwd"), r.URL.Query().Get("session"))
		visible := items[:0]
		for _, item := range items {
			allowed, err := s.temporaryTerminalAccessible(r, item)
			if err != nil {
				writeProblem(w, http.StatusInternalServerError, "terminal unavailable", "temporary workspace ownership could not be checked")
				return
			}
			if allowed {
				visible = append(visible, item)
			}
		}
		writeJSON(w, 200, map[string]any{"items": visible})
	case http.MethodPost:
		if !requireIdempotencyKey(w, r) {
			return
		}
		var body struct {
			CWD       string `json:"cwd"`
			SessionID string `json:"sessionID"`
			Cols      int    `json:"cols"`
			Rows      int    `json:"rows"`
		}
		if !decodeTerminalRequest(w, r, &body) {
			return
		}
		var sessionCWD string
		isTemporarySession := false
		if body.SessionID != "" {
			sess, err := s.st.GetSession(r.Context(), body.SessionID)
			if err != nil {
				writeProblem(w, 404, "session not found", "Choose an existing session")
				return
			}
			sessionCWD = sess.CWD
			isTemporarySession, err = s.st.IsTemporarySession(r.Context(), body.SessionID)
			if err != nil {
				writeProblem(w, http.StatusInternalServerError, "workspace unavailable", "temporary workspace ownership could not be checked")
				return
			}
			if isTemporarySession && strings.TrimSpace(body.CWD) == "" {
				body.CWD = sessionCWD
			}
		}
		if strings.TrimSpace(body.CWD) == "" {
			body.CWD = workspaceRoot(r)
		}
		owner, temporaryWorkspace, err := s.st.TemporaryWorkspaceOwner(r.Context(), body.CWD)
		if err != nil {
			writeProblem(w, http.StatusInternalServerError, "workspace unavailable", "temporary workspace ownership could not be checked")
			return
		}
		if temporaryWorkspace && (body.SessionID == "" || owner != body.SessionID) {
			writeProblem(w, http.StatusConflict, "workspace session mismatch", "a temporary workspace can only be used by its owning session")
			return
		}
		if isTemporarySession && (!temporaryWorkspace || owner != body.SessionID) {
			writeProblem(w, http.StatusConflict, "workspace session mismatch", "a temporary session cannot create a shell outside its assigned workspace")
			return
		}
		if isTemporarySession {
			root, err := s.st.IsTemporaryWorkspaceRoot(r.Context(), body.SessionID, body.CWD)
			if err != nil {
				writeProblem(w, http.StatusInternalServerError, "workspace unavailable", "temporary workspace ownership could not be checked")
				return
			}
			if !root {
				writeProblem(w, http.StatusConflict, "workspace session mismatch", "a temporary session cannot create a shell outside its assigned workspace")
				return
			}
		}
		if !s.requireWorkspaceSession(w, r, body.CWD, body.SessionID) {
			return
		}
		if body.Cols == 0 {
			body.Cols = 100
		}
		if body.Rows == 0 {
			body.Rows = 30
		}
		state, err := s.terminals.Create(r.Context(), body.CWD, body.SessionID, body.Cols, body.Rows)
		if err != nil {
			terminalProblem(w, err)
			return
		}
		writeJSON(w, 201, state)
	default:
		w.Header().Set("Allow", "GET, POST")
		w.WriteHeader(405)
	}
}

func (s *server) handleTerminalSession(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !s.authorizeTerminal(w, r, id) {
		return
	}
	switch r.Method {
	case http.MethodGet:
		state, ok := s.terminals.Get(id)
		if !ok {
			terminalProblem(w, terminal.ErrNotFound)
			return
		}
		writeJSON(w, 200, state)
	case http.MethodDelete:
		if err := s.terminals.Stop(id); err != nil {
			terminalProblem(w, err)
			return
		}
		state, _ := s.terminals.Get(id)
		writeJSON(w, 200, state)
	default:
		w.Header().Set("Allow", "GET, DELETE")
		w.WriteHeader(405)
	}
}

func (s *server) handleTerminalInput(w http.ResponseWriter, r *http.Request) {
	if !s.authorizeTerminal(w, r, r.PathValue("id")) {
		return
	}
	if r.Method != http.MethodPost {
		w.WriteHeader(405)
		return
	}
	if s.ledger == nil {
		writeProblem(w, http.StatusNotImplemented, "terminal delivery unavailable", "terminal input requires the idempotency ledger")
		return
	}
	if !requireIdempotencyKey(w, r) {
		return
	}
	var body struct {
		Text string `json:"text"`
	}
	if !decodeTerminalRequest(w, r, &body) {
		return
	}
	if err := s.terminals.Input(r.PathValue("id"), body.Text); err != nil {
		terminalProblem(w, err)
		return
	}
	writeJSON(w, 200, map[string]bool{"accepted": true})
}

func (s *server) handleTerminalInputStatus(w http.ResponseWriter, r *http.Request) {
	if !s.authorizeTerminal(w, r, r.PathValue("id")) {
		return
	}
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", "GET")
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	if s.ledger == nil {
		writeProblem(w, http.StatusNotImplemented, "terminal delivery unavailable", "terminal input status requires the run ledger")
		return
	}
	key := strings.TrimSpace(r.PathValue("key"))
	if key == "" || len(key) > 200 || strings.ContainsAny(key, "/\\\r\n") {
		writeProblem(w, http.StatusBadRequest, "invalid idempotency key", "terminal input status requires a valid request key")
		return
	}
	path := "/api/v1/terminals/" + r.PathValue("id") + "/input"
	record, err := s.ledger.IdemGet(r.Context(), s.idempotencyScope(r, path), key, time.Now().UnixMilli())
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "terminal delivery unavailable", "terminal input status could not be read")
		return
	}
	if record == nil {
		writeJSON(w, http.StatusOK, map[string]string{"state": "unknown"})
		return
	}
	if record.Status == run.StatusPending {
		writeJSON(w, http.StatusOK, map[string]string{"state": "in-progress"})
		return
	}
	status, err := strconv.Atoi(record.Status)
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "terminal delivery unavailable", "terminal input status is invalid")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"state": "response-stored", "httpStatus": status})
}

func (s *server) handleTerminalResize(w http.ResponseWriter, r *http.Request) {
	if !s.authorizeTerminal(w, r, r.PathValue("id")) {
		return
	}
	if r.Method != http.MethodPost {
		w.WriteHeader(405)
		return
	}
	if !requireIdempotencyKey(w, r) {
		return
	}
	var body struct {
		Cols int `json:"cols"`
		Rows int `json:"rows"`
	}
	if !decodeTerminalRequest(w, r, &body) {
		return
	}
	if err := s.terminals.Resize(r.PathValue("id"), body.Cols, body.Rows); err != nil {
		terminalProblem(w, err)
		return
	}
	state, _ := s.terminals.Get(r.PathValue("id"))
	writeJSON(w, 200, state)
}
