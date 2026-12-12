package server

import (
	"database/sql"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/nemuio-o/createcode/internal/run"
)

func (s *server) handleIdempotencyStatus(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	if s.ledger == nil {
		writeProblem(w, http.StatusNotImplemented, "operation status unavailable", "operation status requires the run ledger")
		return
	}
	key := strings.TrimSpace(r.PathValue("key"))
	if key == "" || len(key) > 200 || strings.ContainsAny(key, "/\\\r\n") {
		writeProblem(w, http.StatusBadRequest, "invalid operation key", "operation status requires a valid idempotency key")
		return
	}
	var path string
	switch r.PathValue("operation") {
	case "create-session":
		path = "/api/v1/sessions"
	case "prompt":
		path = "/api/v1/prompt"
	case "inject":
		path = "/api/v1/inject"
	default:
		writeProblem(w, http.StatusNotFound, "operation status unavailable", "unsupported operation")
		return
	}
	record, err := s.ledger.IdemGet(r.Context(), s.idempotencyScope(r, path), key, time.Now().UnixMilli())
	if err != nil {
		log.Printf("api fault status=%d title=%q requestId=%s detail=%q", http.StatusInternalServerError, "operation status unavailable", w.Header().Get("X-Request-Id"), err.Error())
		writeProblem(w, http.StatusInternalServerError, "operation status unavailable", "operation status could not be read")
		return
	}
	if record == nil {
		requestID := w.Header().Get("X-Request-Id")
		if r.PathValue("operation") == "create-session" {
			sess, err := s.st.GetTemporarySessionByOperation(r.Context(), hashToken(s.token+"\x00"+key))
			if err != nil {
				writeProblem(w, http.StatusInternalServerError, "operation status unavailable", "the temporary session reservation could not be checked")
				return
			}
			if sess != nil {
				response, _ := json.Marshal(map[string]string{"id": sess.ID, "cwd": sess.CWD, "workspaceType": "temporary"})
				if !s.authorizeTemporarySessionResult(w, r, http.StatusCreated, string(response)) {
					return
				}
				writeJSON(w, http.StatusOK, map[string]any{"state": "session-reserved", "id": sess.ID, "cwd": sess.CWD, "requestId": requestID})
				return
			}
			writeJSON(w, http.StatusOK, map[string]string{"state": "not-accepted", "requestId": requestID})
			return
		}
		writeJSON(w, http.StatusOK, map[string]string{"state": "unknown", "requestId": requestID})
		return
	}
	if r.PathValue("operation") == "inject" {
		status, err := strconv.Atoi(record.Status)
		if err != nil {
			writeProblem(w, http.StatusInternalServerError, "operation status unavailable", "operation status is invalid")
			return
		}
		if status >= 200 && status < 300 {
			var response struct {
				Session string `json:"session"`
			}
			if err := json.Unmarshal([]byte(record.Response), &response); err != nil || response.Session == "" {
				writeProblem(w, http.StatusInternalServerError, "operation status unavailable", "stored injection response is invalid")
				return
			}
			allowed, err := s.apiSubjectOwnsTemporarySession(r, response.Session)
			if err != nil {
				writeProblem(w, http.StatusInternalServerError, "operation status unavailable", "temporary session ownership could not be checked")
				return
			}
			if !allowed {
				writeProblem(w, http.StatusNotFound, "operation status unavailable", "the operation does not exist")
				return
			}
		}
	}
	if r.PathValue("operation") == "create-session" {
		status, err := strconv.Atoi(record.Status)
		if err == nil && !s.authorizeTemporarySessionResult(w, r, status, record.Response) {
			return
		}
	}
	if record.Status == run.StatusPending {
		writeJSON(w, http.StatusOK, map[string]string{"state": "in-progress"})
		return
	}
	status, err := strconv.Atoi(record.Status)
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "operation status unavailable", "operation status is invalid")
		return
	}
	result := map[string]any{"state": "response-stored", "httpStatus": status, "requestId": w.Header().Get("X-Request-Id")}
	if r.PathValue("operation") == "create-session" && status >= 200 && status < 300 {
		var body struct {
			ID string `json:"id"`
		}
		if err := json.Unmarshal([]byte(record.Response), &body); err != nil || body.ID == "" {
			writeProblem(w, http.StatusInternalServerError, "operation status unavailable", "stored session response is invalid")
			return
		}
		sess, err := s.st.GetSession(r.Context(), body.ID)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			writeProblem(w, http.StatusInternalServerError, "operation status unavailable", "stored session is no longer available")
			return
		}
		result["id"] = body.ID
		if err == nil {
			result["cwd"] = sess.CWD
		}
	}
	writeJSON(w, http.StatusOK, result)
}
