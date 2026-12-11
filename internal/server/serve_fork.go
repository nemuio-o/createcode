package server

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
)

// handleSessionFork copies a session into a new one (POST {"message": seq}).
// With message, only the messages whose seq is at or below that value are
// copied so a conversation can branch from any point; without it all messages
// are copied. The copy keeps the source cwd and workspace association and is
// titled "<old title> (fork)".
func (s *server) handleSessionFork(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeProblem(w, http.StatusMethodNotAllowed, "method not allowed", "use POST")
		return
	}
	if s.st == nil {
		writeProblem(w, http.StatusNotImplemented, "fork unavailable", "no session store configured")
		return
	}
	if !requireIdempotencyKey(w, r) {
		return
	}
	var body struct {
		Message *int `json:"message"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&body); err != nil && !errors.Is(err, io.EOF) {
		writeProblem(w, http.StatusBadRequest, "invalid body", "expected JSON {\"message\": <seq>}")
		return
	}
	if body.Message != nil && *body.Message < 0 {
		writeProblem(w, http.StatusBadRequest, "bad seq", "message must be zero or greater")
		return
	}
	id := r.PathValue("id")
	if _, err := s.st.GetSession(r.Context(), id); err != nil {
		writeProblem(w, http.StatusNotFound, "not found", "no session "+id)
		return
	}
	if s.live != nil {
		for _, runSession := range s.live.Active() {
			if runSession == id {
				writeProblem(w, http.StatusConflict, "run in progress", "stop the active run before forking this session")
				return
			}
		}
	}
	var cut *int
	if body.Message != nil && *body.Message >= 0 {
		cut = body.Message
	}
	newID, err := s.st.Fork(r.Context(), id, cut)
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "fork failed", "the session could not be copied")
		return
	}
	writeJSON(w, http.StatusCreated, map[string]string{"id": newID})
}
