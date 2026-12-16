package server

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"

	"github.com/nemuio-o/createcode/internal/plugin"
)

type pluginSourcePluginView struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Category    string `json:"category"`
	Author      string `json:"author"`
	Version     string `json:"version"`
	Homepage    string `json:"homepage"`
	Installable bool   `json:"installable"`
	Reason      string `json:"reason"`
	Kind        string `json:"kind"`
	Installed   bool   `json:"installed"`
}

type pluginSourceView struct {
	ID        string                   `json:"id"`
	Repo      string                   `json:"repo"`
	Name      string                   `json:"name"`
	Owner     string                   `json:"owner"`
	UpdatedAt string                   `json:"updatedAt"`
	Plugins   []pluginSourcePluginView `json:"plugins"`
}

func sourceView(src plugin.MarketplaceSource) pluginSourceView {
	view := pluginSourceView{
		ID:        src.ID,
		Repo:      src.Repo,
		Name:      src.Name,
		Owner:     src.Owner,
		UpdatedAt: src.UpdatedAt.UTC().Format("2006-01-02T15:04:05.999999999Z07:00"),
		Plugins:   make([]pluginSourcePluginView, 0, len(src.Plugins)),
	}
	installed := plugin.InstalledMarketplacePlugins()
	for _, p := range src.Plugins {
		view.Plugins = append(view.Plugins, pluginSourcePluginView{
			Name:        p.Name,
			Description: p.Description,
			Category:    p.Category,
			Author:      p.Author,
			Version:     p.Version,
			Homepage:    p.Homepage,
			Installable: p.Installable,
			Reason:      p.Reason,
			Kind:        p.Kind,
			Installed:   installed[p.Name] == src.ID,
		})
	}
	return view
}

func writeSourceProblem(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, plugin.ErrInvalidRepo):
		writeProblem(w, http.StatusBadRequest, "invalid repository", err.Error())
	case errors.Is(err, plugin.ErrSourceExists):
		writeProblem(w, http.StatusConflict, "source already added", "this marketplace source is already configured")
	case errors.Is(err, plugin.ErrSourceNotFound):
		writeProblem(w, http.StatusNotFound, "source not found", "no marketplace source with this id")
	case errors.Is(err, plugin.ErrMarketplaceNotFound):
		writeProblem(w, http.StatusNotFound, "nothing to add", "the repository has no plugin or skill, or is not public")
	case errors.Is(err, plugin.ErrGitHubBusy), errors.Is(err, plugin.ErrGitHubUnreachable):
		writeGitHubProblem(w, err)
	case errors.Is(err, plugin.ErrMarketplaceUnreachable):
		writeProblem(w, http.StatusBadGateway, "marketplace unreachable", "the marketplace could not be fetched")
	case errors.Is(err, plugin.ErrMarketplaceUnreadable):
		writeProblem(w, http.StatusUnprocessableEntity, "marketplace unreadable", err.Error())
	default:
		writeProblem(w, http.StatusInternalServerError, "plugin source failed", err.Error())
	}
}

func writePluginInstallProblem(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, plugin.ErrSourceNotFound),
		errors.Is(err, plugin.ErrPluginNotInSource),
		errors.Is(err, plugin.ErrPluginNotInstalled):
		writeProblem(w, http.StatusNotFound, "plugin not found", err.Error())
	case errors.Is(err, plugin.ErrPluginNameClash):
		writeProblem(w, http.StatusConflict, "plugin name already in use", "a plugin with this name is already installed elsewhere")
	case errors.Is(err, plugin.ErrPluginNotInstallable):
		writeProblem(w, http.StatusUnprocessableEntity, "plugin not installable", err.Error())
	case errors.Is(err, plugin.ErrArchiveUnreachable):
		writeProblem(w, http.StatusBadGateway, "archive unreachable", "the plugin archive could not be downloaded")
	case errors.Is(err, plugin.ErrArchiveInvalid):
		writeProblem(w, http.StatusUnprocessableEntity, "invalid plugin archive", err.Error())
	default:
		writeProblem(w, http.StatusInternalServerError, "plugin install failed", err.Error())
	}
}

func (s *server) handlePluginSources(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		s.listPluginSources(w, r)
	case http.MethodPost:
		s.addPluginSource(w, r)
	default:
		writeProblem(w, http.StatusMethodNotAllowed, "method not allowed", "use GET or POST")
	}
}

func (s *server) listPluginSources(w http.ResponseWriter, r *http.Request) {
	sources, err := plugin.ListMarketplaceSources()
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "plugin sources unavailable", "saved plugin sources could not be listed")
		return
	}
	views := make([]pluginSourceView, 0, len(sources))
	for _, src := range sources {
		views = append(views, sourceView(src))
	}
	writeJSON(w, http.StatusOK, map[string]any{"sources": views})
}

func (s *server) addPluginSource(w http.ResponseWriter, r *http.Request) {
	if !s.requireAdmin(w, r) {
		return
	}
	var body struct {
		Repo string `json:"repo"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<16)).Decode(&body); err != nil {
		writeProblem(w, http.StatusBadRequest, "invalid body", "invalid JSON body")
		return
	}
	src, err := plugin.AddMarketplaceSource(body.Repo)
	if err != nil {
		writeSourceProblem(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, sourceView(src))
}

func (s *server) handlePluginSource(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodDelete {
		writeProblem(w, http.StatusMethodNotAllowed, "method not allowed", "use DELETE")
		return
	}
	if !s.requireAdmin(w, r) {
		return
	}
	id := strings.TrimSpace(r.PathValue("source"))
	if err := plugin.DeleteMarketplaceSource(id); err != nil {
		writeSourceProblem(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"id": id, "removed": true})
}

func (s *server) handlePluginSourceRefresh(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeProblem(w, http.StatusMethodNotAllowed, "method not allowed", "use POST")
		return
	}
	if !s.requireAdmin(w, r) {
		return
	}
	id := strings.TrimSpace(r.PathValue("source"))
	src, err := plugin.RefreshMarketplaceSource(id)
	if err != nil {
		writeSourceProblem(w, err)
		return
	}
	writeJSON(w, http.StatusOK, sourceView(src))
}

func (s *server) handlePluginSourceInstall(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost && r.Method != http.MethodDelete {
		writeProblem(w, http.StatusMethodNotAllowed, "method not allowed", "use POST or DELETE")
		return
	}
	if !s.requireAdmin(w, r) {
		return
	}
	sourceID := strings.TrimSpace(r.PathValue("source"))
	pluginName := strings.TrimSpace(r.PathValue("plugin"))
	root := workspaceRoot(r)
	if r.Method == http.MethodPost {
		p, err := plugin.InstallMarketplacePlugin(sourceID, pluginName, root)
		if err != nil {
			writePluginInstallProblem(w, err)
			return
		}
		writeJSON(w, http.StatusOK, claudePluginView(p))
		return
	}
	if err := plugin.UninstallMarketplacePlugin(sourceID, pluginName, root); err != nil {
		writePluginInstallProblem(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"name": pluginName, "uninstalled": true})
}
