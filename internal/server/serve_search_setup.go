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
		if err := s.searxng.Setup(r.Context(), saveSearxngChoice); err != nil {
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
	fixedBy := ""
	if strings.TrimSpace(os.Getenv("CREATECODE_SEARCH_PROVIDER")) != "" {
		fixedBy = "environment"
	}
	tools, err := toolsconf.Load(workspaceRoot(r))
	if err != nil {
		problem = "the tools configuration could not be read"
	} else {
		if fixedBy == "" {
			if provider, err := search.FromToolsConfig(tools, ""); err == nil && provider != nil {
				fixedBy = "tools"
			}
		}
		if provider, err := toolsSearchProvider(tools, "", "", false); err != nil {
			problem = err.Error()
		} else if provider != nil {
			name = provider.Name()
		}
	}
	// The saved choice does not matter while the tools configuration decides.
	if fixedBy != "tools" && problem == "" {
		if _, err := search.FromEnv(); err != nil {
			problem = err.Error()
		}
	}
	selected := ""
	if settings, _, err := config.ReadEditableUserSettings(); err == nil {
		saved := strings.TrimSpace(settings[searchProviderSetting])
		if svc, ok := search.FindService(saved); ok {
			selected = svc.ID
		} else if (saved == "" || strings.EqualFold(saved, "searxng")) && search.SearxngBaseURL("") != "" {
			selected = "searxng"
		}
	}
	services := make([]map[string]any, 0, len(search.Services()))
	for _, svc := range search.Services() {
		services = append(services, map[string]any{
			"id":        svc.ID,
			"keyURL":    svc.KeyURL,
			"keySource": search.ServiceKeySource(svc.ID),
		})
	}
	writeJSON(w, code, map[string]any{
		"provider": name,
		"problem":  problem,
		"selected": selected,
		"fixedBy":  fixedBy,
		"services": services,
		"searxng":  s.searxng.Status(r.Context()),
	})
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

// updateUserSettingsRetry applies a change and retries when another writer
// changed the file. Returning ok=false skips the write.
func updateUserSettingsRetry(change func(current map[string]string) (map[string]*string, bool)) error {
	var err error
	for range 3 {
		var current map[string]string
		var etag string
		if current, etag, err = config.ReadEditableUserSettings(); err != nil {
			return err
		}
		changes, ok := change(current)
		if !ok {
			return nil
		}
		if _, err = config.UpdateEditableUserSettingsIfMatch(etag, changes); !errors.Is(err, config.ErrUserSettingsConflict) {
			return err
		}
	}
	return err
}

// saveSearxngURL stores the address. With onlyIf it changes nothing unless that
// is the address stored now, so a server the user set up is never forgotten.
func saveSearxngURL(value *string, onlyIf string) error {
	return updateUserSettingsRetry(func(current map[string]string) (map[string]*string, bool) {
		if onlyIf != "" && strings.TrimRight(current[searxngSetting], "/") != onlyIf {
			return nil, false
		}
		return map[string]*string{searxngSetting: value}, true
	})
}

// saveSearxngChoice saves a finished SearXNG setup and makes SearXNG the
// chosen service in one update.
func saveSearxngChoice(base string) error {
	return updateUserSettingsRetry(func(map[string]string) (map[string]*string, bool) {
		return map[string]*string{
			searxngSetting:        &base,
			searchProviderSetting: nil,
		}, true
	})
}
