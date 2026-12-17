package server

import (
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/nemuio-o/createcode/internal/config"
)

type customSearchFields struct {
	Name         string `json:"name"`
	URL          string `json:"url"`
	Format       string `json:"format"`
	Method       string `json:"method"`
	QueryParam   string `json:"queryParam"`
	KeyIn        string `json:"keyIn"`
	KeyName      string `json:"keyName"`
	ResultsPath  string `json:"resultsPath"`
	TitleField   string `json:"titleField"`
	URLField     string `json:"urlField"`
	SnippetField string `json:"snippetField"`
}

func (f customSearchFields) custom(id string) config.CustomSearch {
	return config.CustomSearch{
		ID: id, Name: f.Name, URL: f.URL, Format: f.Format,
		Method: f.Method, QueryParam: f.QueryParam, KeyIn: f.KeyIn, KeyName: f.KeyName,
		ResultsPath: f.ResultsPath, TitleField: f.TitleField, URLField: f.URLField, SnippetField: f.SnippetField,
	}
}

// handleSearchCustomCreate adds a user-defined service and selects it.
func (s *server) handleSearchCustomCreate(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		writeProblem(w, http.StatusMethodNotAllowed, "method not allowed", "use POST")
		return
	}
	if !s.requireAdmin(w, r) {
		return
	}
	var input struct {
		customSearchFields
		APIKey string `json:"apiKey"`
	}
	if !decodeSingleJSONObject(w, r, 12<<10, "invalid search service", "provide a name, URL, and format", &input) {
		return
	}
	entry, err := config.NormalizeCustomSearch(input.custom(""))
	if err != nil {
		writeProblem(w, http.StatusBadRequest, "invalid search service", err.Error())
		return
	}
	key, err := readSingleLineAPIKey(input.APIKey, false)
	if err != nil {
		writeProblem(w, http.StatusBadRequest, "invalid API key", err.Error())
		return
	}
	if key != "" {
		if !secureCredentialTransport(s, r) {
			writeProblem(w, http.StatusBadRequest, "secure connection required", "search keys may be submitted only over local IPC, loopback HTTP, or HTTPS")
			return
		}
		if !config.PlainHTTPAllowed(entry.URL) {
			writeProblem(w, http.StatusBadRequest, "https required", "use an https search URL for non-local hosts when saving a key")
			return
		}
	}

	for attempt := 0; attempt < 2; attempt++ {
		settings, etag, err := config.ReadEditableUserSettings()
		if err != nil {
			writeProblem(w, http.StatusInternalServerError, "settings unavailable", "user settings could not be read")
			return
		}
		customs := config.DecodeCustomSearches(settings["search.custom"])
		if len(customs) >= config.MaxCustomSearches {
			writeProblem(w, http.StatusConflict, "search service limit reached", fmt.Sprintf("at most %d custom search services can be listed", config.MaxCustomSearches))
			return
		}
		for _, existing := range customs {
			if existing.Format == entry.Format && existing.URL == entry.URL {
				writeProblem(w, http.StatusConflict, "already listed", fmt.Sprintf("this address is already listed as %s", existing.Name))
				return
			}
		}
		entry.ID = customSearchID(entry.Name, customs)
		entry, err = config.NormalizeCustomSearch(entry)
		if err != nil {
			writeProblem(w, http.StatusBadRequest, "invalid search service", err.Error())
			return
		}
		next := append(append([]config.CustomSearch{}, customs...), entry)
		encoded, err := config.EncodeCustomSearches(next)
		if err != nil {
			writeProblem(w, http.StatusInternalServerError, "search service not saved", "the custom search list could not be encoded")
			return
		}
		if key != "" {
			if _, err := config.ReplaceSecretKey(entry.SecretName(), key); err != nil {
				writeProblem(w, http.StatusInternalServerError, "key not saved", "the API key could not be saved")
				return
			}
		}
		choice := entry.ID
		_, err = config.UpdateEditableUserSettingsIfMatch(etag, map[string]*string{
			"search.custom":       &encoded,
			searchProviderSetting: &choice,
		})
		if err != nil {
			if key != "" {
				_, _ = config.RemoveSecretKeys(entry.SecretName(), 0)
			}
			if errors.Is(err, config.ErrUserSettingsConflict) && attempt == 0 {
				continue
			}
			if errors.Is(err, config.ErrUserSettingsConflict) {
				writeProblem(w, http.StatusPreconditionFailed, "settings changed", "reload settings before adding a search service")
				return
			}
			writeProblem(w, http.StatusInternalServerError, "settings unavailable", "the custom search service could not be saved")
			return
		}
		data := s.searchSetupData(r)
		data["id"] = entry.ID
		writeJSON(w, http.StatusCreated, data)
		return
	}
	writeProblem(w, http.StatusPreconditionFailed, "settings changed", "reload settings before adding a search service")
}

// handleSearchCustomItem changes or removes one user-defined service.
func (s *server) handleSearchCustomItem(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPut && r.Method != http.MethodDelete {
		w.Header().Set("Allow", "PUT, DELETE")
		writeProblem(w, http.StatusMethodNotAllowed, "method not allowed", "use PUT or DELETE")
		return
	}
	if !s.requireAdmin(w, r) {
		return
	}
	id := strings.TrimSpace(r.PathValue("service"))
	if r.Method == http.MethodDelete {
		s.deleteSearchCustom(w, r, id)
		return
	}
	s.updateSearchCustom(w, r, id)
}

func (s *server) updateSearchCustom(w http.ResponseWriter, r *http.Request, id string) {
	var input customSearchFields
	if !decodeSingleJSONObject(w, r, 12<<10, "invalid search service", "provide a name, URL, and format", &input) {
		return
	}
	updated, err := config.NormalizeCustomSearch(input.custom(id))
	if err != nil {
		writeProblem(w, http.StatusBadRequest, "invalid search service", err.Error())
		return
	}
	for attempt := 0; attempt < 2; attempt++ {
		settings, etag, err := config.ReadEditableUserSettings()
		if err != nil {
			writeProblem(w, http.StatusInternalServerError, "settings unavailable", "user settings could not be read")
			return
		}
		customs := config.DecodeCustomSearches(settings["search.custom"])
		index := -1
		for i, c := range customs {
			if c.ID == id {
				index = i
				break
			}
		}
		if index < 0 {
			writeProblem(w, http.StatusNotFound, "unknown search service", "no custom search service named "+id)
			return
		}
		old := customs[index]
		for i, existing := range customs {
			if i != index && existing.Format == updated.Format && existing.URL == updated.URL {
				writeProblem(w, http.StatusConflict, "already listed", fmt.Sprintf("this address is already listed as %s", existing.Name))
				return
			}
		}
		// A key never follows a change of scheme, host, or port.
		if customSearchHost(old.URL) != customSearchHost(updated.URL) {
			if _, err := config.RemoveSecretKeys(old.SecretName(), 0); err != nil {
				writeProblem(w, http.StatusInternalServerError, "key not removed", "the stored API key could not be removed")
				return
			}
		}
		next := append([]config.CustomSearch{}, customs...)
		next[index] = updated
		encoded, err := config.EncodeCustomSearches(next)
		if err != nil {
			writeProblem(w, http.StatusInternalServerError, "search service not saved", "the custom search list could not be encoded")
			return
		}
		_, err = config.UpdateEditableUserSettingsIfMatch(etag, map[string]*string{"search.custom": &encoded})
		if err != nil {
			if errors.Is(err, config.ErrUserSettingsConflict) && attempt == 0 {
				continue
			}
			if errors.Is(err, config.ErrUserSettingsConflict) {
				writeProblem(w, http.StatusPreconditionFailed, "settings changed", "reload settings before updating a search service")
				return
			}
			writeProblem(w, http.StatusInternalServerError, "settings unavailable", "the custom search service could not be saved")
			return
		}
		s.writeSearchSetup(w, r, http.StatusOK)
		return
	}
	writeProblem(w, http.StatusPreconditionFailed, "settings changed", "reload settings before updating a search service")
}

func (s *server) deleteSearchCustom(w http.ResponseWriter, r *http.Request, id string) {
	for attempt := 0; attempt < 2; attempt++ {
		settings, etag, err := config.ReadEditableUserSettings()
		if err != nil {
			writeProblem(w, http.StatusInternalServerError, "settings unavailable", "user settings could not be read")
			return
		}
		customs := config.DecodeCustomSearches(settings["search.custom"])
		found := false
		next := make([]config.CustomSearch, 0, len(customs))
		for _, c := range customs {
			if c.ID == id {
				found = true
				continue
			}
			next = append(next, c)
		}
		if !found {
			writeProblem(w, http.StatusNotFound, "unknown search service", "no custom search service named "+id)
			return
		}
		encoded, err := config.EncodeCustomSearches(next)
		if err != nil {
			writeProblem(w, http.StatusInternalServerError, "search service not removed", "the custom search list could not be encoded")
			return
		}
		changes := map[string]*string{"search.custom": &encoded}
		if strings.EqualFold(strings.TrimSpace(settings[searchProviderSetting]), id) {
			changes[searchProviderSetting] = nil
		}
		_, err = config.UpdateEditableUserSettingsIfMatch(etag, changes)
		if err != nil {
			if errors.Is(err, config.ErrUserSettingsConflict) && attempt == 0 {
				continue
			}
			if errors.Is(err, config.ErrUserSettingsConflict) {
				writeProblem(w, http.StatusPreconditionFailed, "settings changed", "reload settings before removing a search service")
				return
			}
			writeProblem(w, http.StatusInternalServerError, "settings unavailable", "the custom search service could not be removed")
			return
		}
		if _, err := config.RemoveSecretKeys("search-"+id, 0); err != nil {
			writeProblem(w, http.StatusInternalServerError, "key not removed", "the stored API key could not be removed")
			return
		}
		s.writeSearchSetup(w, r, http.StatusOK)
		return
	}
	writeProblem(w, http.StatusPreconditionFailed, "settings changed", "reload settings before removing a search service")
}

func customSearchID(name string, taken []config.CustomSearch) string {
	var b strings.Builder
	for _, r := range strings.ToLower(name) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
		} else if b.Len() > 0 && !strings.HasSuffix(b.String(), "-") {
			b.WriteByte('-')
		}
	}
	base := strings.Trim(b.String(), "-")
	if len(base) > 32 {
		base = strings.TrimRight(base[:32], "-")
	}
	if base == "" {
		base = "search"
	}
	base = "custom-" + base
	used := map[string]bool{}
	for _, c := range taken {
		used[c.ID] = true
	}
	id := base
	for n := 2; used[id]; n++ {
		suffix := "-" + strconv.Itoa(n)
		id = strings.TrimRight(base[:min(len(base), 64-len(suffix))], "-") + suffix
	}
	return id
}

// customSearchHost is the scheme, host, and port that decide whether a saved
// key may stay with a service after an edit.
func customSearchHost(raw string) string {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return ""
	}
	return strings.ToLower(u.Scheme) + "://" + strings.ToLower(u.Host)
}
