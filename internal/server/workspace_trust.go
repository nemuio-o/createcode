package server

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"

	"github.com/nemuio-o/createcode/internal/workspacetrust"
)

func (s *server) handleWorkspaceTrust(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		root := workspaceRoot(r)
		if !s.requireWorkspaceSession(w, r, root, r.URL.Query().Get("sessionID")) {
			return
		}
		writeJSON(w, http.StatusOK, workspaceTrustView(root))
	case http.MethodPut:

		if !s.requireAdmin(w, r) {
			return
		}
		var body struct {
			Trusted *bool `json:"trusted"`

			Scope string `json:"scope"`
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, 1<<12)).Decode(&body); err != nil {
			writeProblem(w, http.StatusBadRequest, "invalid body", err.Error())
			return
		}
		if body.Trusted == nil {
			writeProblem(w, http.StatusBadRequest, "invalid body", "trusted is required")
			return
		}
		root := workspaceRoot(r)
		target := root
		switch body.Scope {
		case "", "workspace":
		case "parent":
			target = filepath.Dir(workspacetrust.Canonical(root))
		default:
			writeProblem(w, http.StatusBadRequest, "invalid body", `scope must be "workspace" or "parent"`)
			return
		}
		if info, err := os.Stat(target); err != nil || !info.IsDir() {
			writeProblem(w, http.StatusBadRequest, "invalid workspace", "the workspace folder does not exist")
			return
		}
		if err := workspacetrust.Set(target, *body.Trusted); err != nil {
			status := http.StatusInternalServerError
			if errors.Is(err, workspacetrust.ErrFilesystemRoot) {
				status = http.StatusBadRequest
			}
			writeProblem(w, status, "update failed", err.Error())
			return
		}
		writeJSON(w, http.StatusOK, workspaceTrustView(root))
	default:
		writeProblem(w, http.StatusMethodNotAllowed, "method not allowed", "use GET or PUT")
	}
}

type workspaceTrustResponse struct {
	workspacetrust.Decision
	Restricted bool `json:"restricted"`

	Ignored []string `json:"ignored"`
}

func workspaceTrustView(root string) workspaceTrustResponse {
	d := workspacetrust.Check(root)
	out := workspaceTrustResponse{Decision: d, Restricted: !d.Trusted, Ignored: []string{}}
	if d.Trusted {
		return out
	}
	for _, rel := range []string{".createcode/permissions", ".createcode/hooks.json"} {
		if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(rel))); err == nil {
			out.Ignored = append(out.Ignored, rel)
		}
	}
	return out
}
