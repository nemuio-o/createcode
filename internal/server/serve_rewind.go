package server

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/nemuio-o/createcode/internal/checkpoint"
	"github.com/nemuio-o/createcode/internal/rewind"
	"github.com/nemuio-o/createcode/internal/session"
)

type rewindRequest struct {
	Message *int   `json:"message"`
	NoFiles bool   `json:"noFiles,omitempty"`
	Mode    string `json:"mode,omitempty"`
	DryRun  bool   `json:"dryRun,omitempty"`
}

// handleRewind truncates a session at a message and restores the files
// checkpointed before it. A dry run reports the difference without changing
// state.
func (s *server) handleRewind(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeProblem(w, http.StatusMethodNotAllowed, "method not allowed", "use POST")
		return
	}
	id := r.PathValue("id")
	for _, sid := range s.live.Active() {
		if sid == id {
			writeProblem(w, http.StatusConflict, "session busy", "stop the active run before rewinding this session")
			return
		}
	}
	var body rewindRequest
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeProblem(w, http.StatusBadRequest, "invalid body", "invalid JSON body")
		return
	}
	if body.Message == nil || *body.Message < 0 {
		writeProblem(w, http.StatusBadRequest, "invalid body", "message must be a non-negative integer")
		return
	}
	mode := strings.TrimSpace(body.Mode)
	switch mode {
	case "", rewind.ModeBoth, rewind.ModeConversation, rewind.ModeCode:
	default:
		writeProblem(w, http.StatusBadRequest, "invalid mode", "mode must be both, conversation, or code")
		return
	}
	if body.NoFiles && (mode == rewind.ModeBoth || mode == rewind.ModeCode) {
		writeProblem(w, http.StatusBadRequest, "invalid mode", "noFiles cannot be combined with mode both or code")
		return
	}
	sess, err := s.st.GetSession(r.Context(), id)
	if err != nil {
		writeProblem(w, http.StatusNotFound, "not found", "no session "+id)
		return
	}
	root := sess.CWD
	if root == "" {
		root = workspaceRoot(r)
	}
	if !s.requireWorkspaceSession(w, r, root, id) {
		return
	}
	cp, err := checkpoint.New(s.st.DB())
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "checkpoints unavailable", err.Error())
		return
	}
	res, err := rewind.Run(r.Context(), s.st, cp, rewind.Options{
		SessionID:  id,
		MessageSeq: *body.Message,
		Root:       root,
		NoFiles:    body.NoFiles,
		Mode:       mode,
		DryRun:     body.DryRun,
	})
	if err != nil {
		if errors.Is(err, session.ErrMessageNotFound) {
			writeProblem(w, http.StatusNotFound, "not found", "no such message")
			return
		}
		writeProblem(w, http.StatusInternalServerError, "rewind failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, res)
}
