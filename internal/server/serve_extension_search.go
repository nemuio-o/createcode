package server

import (
	"errors"
	"net/http"

	"github.com/nemuio-o/createcode/internal/mcp"
	"github.com/nemuio-o/createcode/internal/plugin"
)

// These reads leave the server: the words go to GitHub or the MCP registry. So
// they need the same right as adding something, and are made only when asked.

func (s *server) handlePluginGitHubSearch(w http.ResponseWriter, r *http.Request) {
	if !s.allowExtensionSearch(w, r) {
		return
	}
	items, err := plugin.SearchGitHub(r.URL.Query().Get("kind"), r.URL.Query().Get("q"))
	switch {
	case errors.Is(err, plugin.ErrInvalidSearch):
		writeProblem(w, http.StatusBadRequest, "invalid search", err.Error())
	case err != nil:
		writeGitHubProblem(w, err)
	default:
		writeJSON(w, http.StatusOK, map[string]any{"items": items})
	}
}

func (s *server) handlePluginGitHubRepo(w http.ResponseWriter, r *http.Request) {
	if !s.allowExtensionSearch(w, r) {
		return
	}
	src, err := plugin.PreviewGitHubRepo(r.PathValue("owner") + "/" + r.PathValue("repo"))
	if err != nil {
		writeSourceProblem(w, err)
		return
	}
	writeJSON(w, http.StatusOK, sourceView(src))
}

func (s *server) handleMCPRegistry(w http.ResponseWriter, r *http.Request) {
	if !s.allowExtensionSearch(w, r) {
		return
	}
	items, err := mcp.SearchRegistry(r.URL.Query().Get("q"))
	switch {
	case errors.Is(err, mcp.ErrInvalidSearch):
		writeProblem(w, http.StatusBadRequest, "invalid search", err.Error())
	case errors.Is(err, mcp.ErrRegistryBusy):
		writeProblem(w, http.StatusTooManyRequests, "search limit reached", "the MCP registry accepts no more searches right now; try again in a minute")
	case err != nil:
		writeProblem(w, http.StatusBadGateway, "MCP registry unreachable", "the MCP registry could not be searched")
	default:
		writeJSON(w, http.StatusOK, map[string]any{"items": items})
	}
}

func (s *server) handleMCPGitHubRepo(w http.ResponseWriter, r *http.Request) {
	if !s.allowExtensionSearch(w, r) {
		return
	}
	items, err := mcp.RepoSetups(r.PathValue("owner") + "/" + r.PathValue("repo"))
	switch {
	case errors.Is(err, plugin.ErrGitHubBusy), errors.Is(err, plugin.ErrGitHubUnreachable):
		writeGitHubProblem(w, err)
	case err != nil:
		writeSourceProblem(w, err)
	default:
		writeJSON(w, http.StatusOK, map[string]any{"items": items})
	}
}

func (s *server) allowExtensionSearch(w http.ResponseWriter, r *http.Request) bool {
	if r.Method != http.MethodGet {
		writeProblem(w, http.StatusMethodNotAllowed, "method not allowed", "use GET")
		return false
	}
	return s.requireAdmin(w, r)
}

func writeGitHubProblem(w http.ResponseWriter, err error) {
	if errors.Is(err, plugin.ErrGitHubBusy) {
		writeProblem(w, http.StatusTooManyRequests, "GitHub limit reached", "GitHub accepts no more requests from this computer right now; try again later")
		return
	}
	writeProblem(w, http.StatusBadGateway, "GitHub unreachable", "GitHub could not be reached")
}
