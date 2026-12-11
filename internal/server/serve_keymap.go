package server

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"github.com/nemuio-o/createcode/internal/keymap"
)

// handleKeymap returns the effective keymap (GET) or atomically saves the
// user-level keymap after validation (PUT).
func (s *server) handleKeymap(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		resolved, err := keymap.Resolve(workspaceRoot(r))
		if err != nil {
			writeProblem(w, http.StatusInternalServerError, "keymap unavailable", err.Error())
			return
		}
		writeJSON(w, http.StatusOK, resolved)
	case http.MethodPut:
		if !s.requireAdmin(w, r) {
			return
		}
		var cfg keymap.Config
		decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20))
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&cfg); err != nil {
			writeProblem(w, http.StatusBadRequest, "invalid keymap", err.Error())
			return
		}
		if err := decoder.Decode(new(any)); err != io.EOF {
			writeProblem(w, http.StatusBadRequest, "invalid keymap", "expected one JSON keymap object")
			return
		}
		cfg.Normalize()
		if err := cfg.Validate(); err != nil {
			writeKeymapValidationProblem(w, err)
			return
		}
		if err := keymap.SaveUser(cfg); err != nil {
			writeKeymapSaveProblem(w, err)
			return
		}
		resolved, err := keymap.Resolve(workspaceRoot(r))
		if err != nil {
			writeProblem(w, http.StatusInternalServerError, "keymap unavailable", err.Error())
			return
		}
		writeJSON(w, http.StatusOK, resolved)
	default:
		w.Header().Set("Allow", "GET, PUT")
		writeProblem(w, http.StatusMethodNotAllowed, "method not allowed", "use GET or PUT")
	}
}

func writeKeymapValidationProblem(w http.ResponseWriter, err error) {
	status := http.StatusUnprocessableEntity
	if errors.Is(err, keymap.ErrDuplicateKey) {
		status = http.StatusConflict
	}
	writeProblem(w, status, "invalid keymap", err.Error())
}

func writeKeymapSaveProblem(w http.ResponseWriter, err error) {
	if errors.Is(err, keymap.ErrDuplicateKey) {
		writeProblem(w, http.StatusConflict, "invalid keymap", err.Error())
		return
	}
	if errors.Is(err, keymap.ErrComplexWhen) {
		writeProblem(w, http.StatusUnprocessableEntity, "invalid keymap", err.Error())
		return
	}
	writeProblem(w, http.StatusInternalServerError, "keymap unavailable", err.Error())
}
