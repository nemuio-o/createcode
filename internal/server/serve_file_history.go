package server

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/nemuio-o/createcode/internal/checkpoint"
)

type fileHistoryResponse struct {
	Items    []checkpoint.Version `json:"items"`
	Proposal checkpoint.Proposal  `json:"proposal"`
}

// historySessionID reads the session filter shared by the history GET and the
// restore POST: the session query, then sessionID.
func historySessionID(r *http.Request) string {
	sessionID := strings.TrimSpace(r.URL.Query().Get("session"))
	if sessionID == "" {
		sessionID = strings.TrimSpace(r.URL.Query().Get("sessionID"))
	}
	return sessionID
}

// handleFilesHistory returns the checkpoint snapshots for one workspace file,
// newest first, plus the AI's last proposal for the file.
func (s *server) handleFilesHistory(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeProblem(w, http.StatusMethodNotAllowed, "method not allowed", "use GET")
		return
	}
	root := workspaceRoot(r)
	sessionID := historySessionID(r)
	if !s.requireWorkspaceSession(w, r, root, sessionID) {
		return
	}
	rel, ok := cleanWorkspaceRel(r.URL.Query().Get("path"), false)
	if !ok {
		writeProblem(w, http.StatusBadRequest, "invalid path", "path must be a relative file path inside the workspace")
		return
	}
	limit := parseLimit(r.URL.Query().Get("limit"), 50, 500)
	cp, err := checkpoint.New(s.st.DB())
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "history unavailable", err.Error())
		return
	}
	items, err := cp.History(r.Context(), root, rel, sessionID, limit)
	if err != nil {
		writeProblem(w, http.StatusBadRequest, "history failed", err.Error())
		return
	}
	if items == nil {
		items = []checkpoint.Version{}
	}
	// The proposal is the newest agent/legacy row for the path regardless of the
	// limit, so "restore" is offered even when the page shows fewer rows.
	proposal, err := cp.Proposal(r.Context(), root, rel, sessionID)
	if err != nil {
		writeProblem(w, http.StatusBadRequest, "history failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, fileHistoryResponse{Items: items, Proposal: proposal})
}

type fileHistoryRestoreRequest struct {
	Path         string `json:"path"`
	Target       string `json:"target"`
	ExpectedETag string `json:"expected_etag"`
}

type fileHistoryRestoreResponse struct {
	Path     string `json:"path"`
	Restored bool   `json:"restored"`
	ETag     string `json:"etag"`
}

// handleFilesHistoryRestore writes the AI's last proposal back over a file. It is
// the server-side twin of the CLI restore: the current content is saved as an
// origin "restore" row before the proposal is written. Guards match the history
// GET; the caller must also send the current ETag so a concurrent edit is never
// silently overwritten (409 with the current ETag).
func (s *server) handleFilesHistoryRestore(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeProblem(w, http.StatusMethodNotAllowed, "method not allowed", "use POST")
		return
	}
	root := workspaceRoot(r)
	sessionID := historySessionID(r)
	if !s.requireWorkspaceSession(w, r, root, sessionID) {
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	raw, err := io.ReadAll(r.Body)
	if err != nil {
		writeProblem(w, http.StatusBadRequest, "read failed", "request body could not be read")
		return
	}
	var body fileHistoryRestoreRequest
	if err := json.Unmarshal(raw, &body); err != nil {
		writeProblem(w, http.StatusBadRequest, "invalid body", "path and expected_etag are required")
		return
	}
	rel, ok := cleanWorkspaceRel(body.Path, false)
	if !ok {
		writeProblem(w, http.StatusBadRequest, "invalid path", "path must be a relative file path inside the workspace")
		return
	}
	if strings.TrimSpace(body.Target) != "" && body.Target != "proposal" {
		writeProblem(w, http.StatusBadRequest, "invalid target", "target must be proposal")
		return
	}
	expected := strings.TrimSpace(body.ExpectedETag)
	if expected == "" {
		writeProblem(w, http.StatusBadRequest, "etag required", "expected_etag is required")
		return
	}

	cp, err := checkpoint.New(s.st.DB())
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "history unavailable", err.Error())
		return
	}

	s.fileMu.Lock()
	defer s.fileMu.Unlock()

	current, currentExists, err := readWorkspaceContent(root, rel)
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "read failed", err.Error())
		return
	}
	proposal, err := cp.Proposal(r.Context(), root, rel, sessionID)
	if err != nil {
		writeProblem(w, http.StatusBadRequest, "history failed", err.Error())
		return
	}
	// Report a missing proposal before the etag check: a never-written file has
	// an empty etag that the client could not send as expected_etag.
	if !proposal.Available {
		switch proposal.Reason {
		case "too_large", "legacy":
			writeProblem(w, http.StatusUnprocessableEntity, "proposal unavailable", "the AI's proposal cannot be restored: "+proposal.Reason)
		default:
			writeProblem(w, http.StatusNotFound, "no proposal", "the AI has no saved version of this file")
		}
		return
	}
	if proposal.ETag != expected {
		writeFilesConflict(w, current, currentExists)
		return
	}

	res, err := cp.RestoreProposal(r.Context(), root, rel, sessionID)
	if err != nil {
		var unavailable *checkpoint.ProposalUnavailableError
		if errors.As(err, &unavailable) {
			writeProblem(w, http.StatusUnprocessableEntity, "proposal unavailable", "the AI's proposal cannot be restored: "+unavailable.Reason)
			return
		}
		writeProblem(w, http.StatusInternalServerError, "restore failed", err.Error())
		return
	}
	etag := res.ETag
	if etag == "" {
		if restored, exists, rerr := readWorkspaceContent(root, rel); rerr == nil && exists {
			etag = fileETag(restored)
		}
	}
	w.Header().Set("ETag", etag)
	writeJSON(w, http.StatusOK, fileHistoryRestoreResponse{
		Path:     filepath.ToSlash(rel),
		Restored: true,
		ETag:     etag,
	})
}

// readWorkspaceContent reads a workspace-relative file, reporting whether it
// exists. A missing file is not an error.
func readWorkspaceContent(root, rel string) ([]byte, bool, error) {
	workspace, err := os.OpenRoot(root)
	if err != nil {
		return nil, false, err
	}
	defer workspace.Close()
	data, err := workspace.ReadFile(rel)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, false, nil
		}
		return nil, false, err
	}
	return data, true, nil
}
