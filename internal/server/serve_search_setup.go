package server

import (
	"context"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/nemuio-o/createcode/internal/config"
	"github.com/nemuio-o/createcode/internal/search"
	"github.com/nemuio-o/createcode/internal/searxng"
	"github.com/nemuio-o/createcode/internal/toolsconf"
)

const searxngSetting = "searxng.url"

func newSearchManager() *searxng.Manager {
	return searxng.New(filepath.Join(filepath.Dir(config.UserConfigPath()), "searxng"))
}

// handleSearchSetup reports which service web search uses, sets up a private
// SearXNG container (POST), or removes the one it created (DELETE). The POST is
// the consent: nothing is downloaded or started before it.
func (s *server) handleSearchSetup(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		s.writeSearchSetup(w, r, http.StatusOK)
	case http.MethodPost:
		if !s.requireAdmin(w, r) {
			return
		}
		if err := s.searxng.Setup(r.Context(), func(base string) error { return saveSearxngURL(&base, "") }); err != nil {
			writeSearchSetupProblem(w, err)
			return
		}
		s.writeSearchSetup(w, r, http.StatusAccepted)
	case http.MethodDelete:
		if !s.requireAdmin(w, r) {
			return
		}
		base, err := s.searxng.Remove(r.Context())
		if err != nil {
			writeSearchSetupProblem(w, err)
			return
		}
		if base != "" {
			if err := saveSearxngURL(nil, base); err != nil {
				writeProblem(w, http.StatusInternalServerError, "settings unavailable", "SearXNG was removed, but its saved address could not be cleared")
				return
			}
		}
		s.writeSearchSetup(w, r, http.StatusOK)
	default:
		w.Header().Set("Allow", "GET, POST, DELETE")
		writeProblem(w, http.StatusMethodNotAllowed, "method not allowed", "use GET, POST, or DELETE")
	}
}

func writeSearchSetupProblem(w http.ResponseWriter, err error) {
	if errors.Is(err, searxng.ErrBusy) || errors.Is(err, searxng.ErrNoRuntime) {
		writeProblem(w, http.StatusConflict, "web search setup unavailable", err.Error())
		return
	}
	writeProblem(w, http.StatusInternalServerError, "web search setup failed", err.Error())
}

func (s *server) writeSearchSetup(w http.ResponseWriter, r *http.Request, code int) {
	name, problem := "", ""
	if strings.TrimSpace(os.Getenv("CREATECODE_SEARCH_PROVIDER")) != "" {
		if _, err := search.FromEnv(); err != nil {
			problem = err.Error()
		}
	}
	tools, err := toolsconf.Load(workspaceRoot(r))
	if err != nil {
		problem = "the tools configuration could not be read"
	} else if provider, err := toolsSearchProvider(tools, "", "", false); err != nil {
		problem = err.Error()
	} else if provider != nil {
		name = provider.Name()
	}
	writeJSON(w, code, map[string]any{"provider": name, "problem": problem, "searxng": s.searxng.Status(r.Context())})
}

// startSearch restarts the native SearXNG instance when the saved address
// points at it. It returns at once; the manager works in the background.
func (s *server) startSearch(ctx context.Context) {
	settings, _, err := config.ReadEditableUserSettings()
	if err != nil {
		return
	}
	current := strings.TrimSpace(settings[searxngSetting])
	s.searxng.Start(ctx, current, func(base string) error { return saveSearxngURL(&base, "") })
}

// saveSearxngURL stores the address. With onlyIf it changes nothing unless that
// is the address stored now, so a server the user set up is never forgotten.
func saveSearxngURL(value *string, onlyIf string) error {
	var err error
	for range 3 {
		var current map[string]string
		var etag string
		if current, etag, err = config.ReadEditableUserSettings(); err != nil {
			return err
		}
		if onlyIf != "" && strings.TrimRight(current[searxngSetting], "/") != onlyIf {
			return nil
		}
		if _, err = config.UpdateEditableUserSettingsIfMatch(etag, map[string]*string{searxngSetting: value}); !errors.Is(err, config.ErrUserSettingsConflict) {
			return err
		}
	}
	return err
}
