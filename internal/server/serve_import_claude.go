package server

import (
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/nemuio-o/createcode/internal/compat"
)

// handleImportClaudeCode imports one Claude Code transcript (.jsonl under
// ~/.claude/projects) as a new session. Body {"path": "..."}.
func (s *server) handleImportClaudeCode(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeProblem(w, http.StatusMethodNotAllowed, "method not allowed", "use POST")
		return
	}
	if s.st == nil {
		writeProblem(w, http.StatusNotImplemented, "import unavailable", "no session store configured")
		return
	}
	if !requireIdempotencyKey(w, r) {
		return
	}
	var body struct {
		Path string `json:"path"`
	}
	r.Body = http.MaxBytesReader(w, r.Body, 1<<16)
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeProblem(w, http.StatusBadRequest, "invalid body", "expected JSON {\"path\": ...}")
		return
	}
	if strings.TrimSpace(body.Path) == "" {
		writeProblem(w, http.StatusBadRequest, "invalid body", "path is required")
		return
	}
	if !strings.EqualFold(filepath.Ext(strings.TrimSpace(body.Path)), ".jsonl") {
		writeProblem(w, http.StatusBadRequest, "invalid transcript", "only .jsonl transcript files can be imported")
		return
	}
	if _, err := os.Stat(strings.TrimSpace(body.Path)); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			writeProblem(w, http.StatusNotFound, "not found", "no transcript at that path")
			return
		}
		writeProblem(w, http.StatusBadRequest, "invalid transcript", "the transcript path could not be read")
		return
	}
	if _, err := compat.ValidateTranscriptPath(body.Path); err != nil {
		writeProblem(w, http.StatusBadRequest, "invalid transcript", err.Error())
		return
	}
	exp, err := compat.ReadClaudeTranscript(body.Path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			writeProblem(w, http.StatusNotFound, "not found", "no transcript at that path")
			return
		}
		writeProblem(w, http.StatusBadRequest, "invalid transcript", err.Error())
		return
	}
	id, err := s.st.Import(r.Context(), &exp)
	if err != nil {
		writeProblem(w, http.StatusBadRequest, "import failed", "the transcript could not be imported")
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"id": id})
}
