package server

import (
	"net/http"
	"os"
	"path/filepath"

	"github.com/nemuio-o/createcode/internal/approval"
	"github.com/nemuio-o/createcode/internal/sandboxmode"
)

// handleSandboxStatus reports how sandbox mode applies to the request's
// workspace. It is read-only and never mutates a workspace.
func (s *server) handleSandboxStatus(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeProblem(w, http.StatusMethodNotAllowed, "method not allowed", "use GET")
		return
	}
	root, err := filepath.Abs(workspaceRoot(r))
	if err != nil {
		writeProblem(w, http.StatusBadRequest, "invalid cwd", "cwd must be a resolvable path")
		return
	}
	info, err := os.Stat(root)
	if err != nil || !info.IsDir() {
		writeProblem(w, http.StatusBadRequest, "invalid cwd", "cwd must be an existing directory")
		return
	}
	if !s.requireWorkspaceSession(w, r, root, r.URL.Query().Get("sessionID")) {
		return
	}
	writeJSON(w, http.StatusOK, sandboxmode.Inspect(root, approval.ModeFromEnv(false)))
}
