package server

import (
	"encoding/json"
	"net/http"
	"strings"

	"github.com/nemuio-o/createcode/internal/config"
)

type externalDirectoriesResponse struct {
	// User is the editable user-level allowlist.
	User []string `json:"user"`
	// Project is the read-only list from the project config of ?cwd=.
	Project []string `json:"project"`
}

// handleExternalDirectories reads or replaces the user-level list of folders
// outside the workspace that tools may use. The list applies to every session
// this server runs, so only the server's own token (the operator) may read or
// change it; API tokens are refused even with the admin scope.
func (s *server) handleExternalDirectories(w http.ResponseWriter, r *http.Request) {
	if info, ok := authFrom(r.Context()); ok && !info.operator {
		writeProblemCode(w, http.StatusForbidden, "operator_only", "only the server token can change folder access")
		return
	}
	switch r.Method {
	case http.MethodGet:
		s.writeExternalDirectories(w, r)
	case http.MethodPut:
		var input struct {
			Directories []string `json:"directories"`
		}
		decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64*1024))
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&input); err != nil {
			writeProblem(w, http.StatusBadRequest, "invalid body", "send {\"directories\": [...]}")
			return
		}
		if len(input.Directories) > 100 {
			writeProblem(w, http.StatusBadRequest, "too many folders", "allow at most 100 folders")
			return
		}
		dirs, err := config.NormalizeExternalDirectories(input.Directories)
		if err != nil {
			writeProblem(w, http.StatusUnprocessableEntity, "invalid folder", err.Error())
			return
		}
		if err := config.SetUserExternalDirectories(dirs); err != nil {
			writeProblem(w, http.StatusInternalServerError, "save failed", "the user config could not be written")
			return
		}
		s.writeExternalDirectories(w, r)
	default:
		w.Header().Set("Allow", "GET, PUT")
		writeProblem(w, http.StatusMethodNotAllowed, "method not allowed", "use GET or PUT")
	}
}

func (s *server) writeExternalDirectories(w http.ResponseWriter, r *http.Request) {
	out := externalDirectoriesResponse{
		User:    nonNil(config.ExternalDirectoriesInFile(config.UserConfigPath())),
		Project: []string{},
	}
	if cwd := strings.TrimSpace(r.URL.Query().Get("cwd")); cwd != "" {
		out.Project = nonNil(config.ExternalDirectoriesInFile(config.ProjectConfigPath(cwd)))
	}
	writeJSON(w, http.StatusOK, out)
}

func nonNil(v []string) []string {
	if v == nil {
		return []string{}
	}
	return v
}
