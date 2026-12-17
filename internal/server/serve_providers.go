package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/nemuio-o/createcode/internal/config"
	"github.com/nemuio-o/createcode/internal/model"
	"github.com/nemuio-o/createcode/internal/providerpreset"
)

func (s *server) handleProviderPresets(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		cfg := config.Resolve()
		items := providerpreset.Available()
		response := make([]map[string]any, 0, len(items))
		for _, preset := range items {
			item, err := providerResponseItem(cfg, preset)
			if err != nil {
				writeProblem(w, http.StatusInternalServerError, "providers unavailable", "provider credential status could not be read")
				return
			}
			response = append(response, item)
		}
		writeJSON(w, http.StatusOK, map[string]any{"items": response})
	case http.MethodPost:
		s.handleProviderCreate(w, r)
	default:
		w.Header().Set("Allow", "GET, POST")
		writeProblem(w, http.StatusMethodNotAllowed, "method not allowed", "use GET or POST")
	}
}

func providerInUse(cfg config.Config, preset providerpreset.Preset) bool {
	return config.SameProviderURL(cfg.BaseURL, preset.BaseURL)
}

func providerConnected(cfg config.Config, preset providerpreset.Preset, storedKeys int) bool {
	if storedKeys > 0 || preset.Custom {
		return true
	}
	return providerInUse(cfg, preset) && cfg.APIKey != ""
}

func providerResponseItem(cfg config.Config, preset providerpreset.Preset) (map[string]any, error) {
	keys, err := config.KeyPool(preset.KeyName)
	if err != nil {
		return nil, err
	}
	item := map[string]any{
		"id": preset.ID, "name": preset.Name, "baseURL": preset.BaseURL,
		"model": preset.Model, "modelName": preset.ModelName, "keyURL": preset.KeyURL,
		"keyConfigured": len(keys) > 0,
		"protocol":      preset.Protocol,
		"custom":        preset.Custom,
		"connected":     providerConnected(cfg, preset, len(keys)),
		"modelCount":    0,
	}
	if models, at, ok := model.List(preset.ID); ok {
		item["modelsAt"] = at.UTC().Format(time.RFC3339)
		item["modelCount"] = len(models)
	}
	return item, nil
}

func validateProviderName(raw string) (string, error) {
	name := strings.TrimSpace(raw)
	if !utf8.ValidString(name) || utf8.RuneCountInString(name) < 1 || utf8.RuneCountInString(name) > 60 {
		return "", errors.New("name must contain 1 to 60 printable characters")
	}
	for _, r := range name {
		if unicode.IsControl(r) || !unicode.IsPrint(r) {
			return "", errors.New("name must contain printable characters only")
		}
	}
	return name, nil
}

func validateProviderProtocol(raw string) (string, error) {
	protocol := strings.ToLower(strings.TrimSpace(raw))
	switch protocol {
	case "openai", "anthropic":
		return protocol, nil
	default:
		return "", errors.New("protocol must be openai or anthropic")
	}
}

func validateProviderAPIKey(raw string) (string, error) {
	key := strings.TrimSpace(raw)
	if key == "" {
		return "", nil
	}
	if len(key) > 8<<10 || strings.ContainsAny(key, "\r\n") {
		return "", errors.New("the API key must be a single non-empty line no longer than 8 KiB")
	}
	return key, nil
}

func isBuiltInProvider(id string) bool {
	for _, preset := range providerpreset.All() {
		if preset.ID == id {
			return true
		}
	}
	return false
}

func providerSchemeHost(raw string) string {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return ""
	}
	return strings.ToLower(u.Scheme) + "://" + strings.ToLower(u.Host)
}

func (s *server) handleProviderCreate(w http.ResponseWriter, r *http.Request) {
	if !s.requireAdmin(w, r) {
		return
	}
	mediaType, _, mediaErr := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if mediaErr != nil || mediaType != "application/json" {
		writeProblem(w, http.StatusUnsupportedMediaType, "unsupported media type", "use application/json")
		return
	}
	var input struct {
		Name     string `json:"name"`
		BaseURL  string `json:"baseURL"`
		Protocol string `json:"protocol"`
		APIKey   string `json:"apiKey"`
	}
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 12<<10))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&input); err != nil {
		writeProblem(w, http.StatusBadRequest, "invalid provider", "provide a name, baseURL, and protocol")
		return
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		writeProblem(w, http.StatusBadRequest, "invalid provider", "provide one JSON object")
		return
	}
	name, err := validateProviderName(input.Name)
	if err != nil {
		writeProblem(w, http.StatusBadRequest, "invalid provider name", err.Error())
		return
	}
	protocol, err := validateProviderProtocol(input.Protocol)
	if err != nil {
		writeProblem(w, http.StatusBadRequest, "invalid provider protocol", err.Error())
		return
	}
	baseURL, err := config.NormalizeProviderURL(input.BaseURL, protocol)
	if err != nil {
		writeProblem(w, http.StatusBadRequest, "invalid provider URL", err.Error())
		return
	}
	key, err := validateProviderAPIKey(input.APIKey)
	if err != nil {
		writeProblem(w, http.StatusBadRequest, "invalid API key", err.Error())
		return
	}
	if key != "" {
		if !secureCredentialTransport(s, r) {
			writeProblem(w, http.StatusBadRequest, "secure connection required", "provider keys may be submitted only over local IPC, loopback HTTP, or HTTPS")
			return
		}
		if !config.PlainHTTPAllowed(baseURL) {
			writeProblem(w, http.StatusBadRequest, "https required", "use an https provider URL for non-local hosts when saving an API key")
			return
		}
	}
	for attempt := 0; attempt < 2; attempt++ {
		settings, etag, err := config.ReadEditableUserSettings()
		if err != nil {
			writeProblem(w, http.StatusInternalServerError, "settings unavailable", "user settings could not be read")
			return
		}
		customs := config.DecodeCustomProviders(settings["providers.custom"])
		if len(customs) >= 50 {
			writeProblem(w, http.StatusConflict, "provider limit reached", "at most 50 custom providers can be listed")
			return
		}
		presets := providerpreset.WithCustom(customs)
		if existing, ok := providerpreset.ForURL(presets, baseURL); ok {
			writeProblem(w, http.StatusConflict, "already listed", fmt.Sprintf("this URL is already listed as %s", existing.Name))
			return
		}
		id := providerpreset.NewID(name, presets)
		entry := config.CustomProvider{ID: id, Name: name, BaseURL: baseURL, Protocol: protocol}
		next := append(append([]config.CustomProvider{}, customs...), entry)
		encoded, err := config.EncodeCustomProviders(next)
		if err != nil {
			writeProblem(w, http.StatusInternalServerError, "provider not saved", "custom provider list could not be encoded")
			return
		}
		value := encoded
		updatedETag, err := config.UpdateEditableUserSettingsIfMatch(etag, map[string]*string{"providers.custom": &value})
		if err != nil {
			if errors.Is(err, config.ErrUserSettingsConflict) && attempt == 0 {
				continue
			}
			if errors.Is(err, config.ErrUserSettingsConflict) {
				writeProblem(w, http.StatusPreconditionFailed, "settings changed", "reload settings before adding a provider")
				return
			}
			writeProblem(w, http.StatusInternalServerError, "settings unavailable", "custom provider could not be saved")
			return
		}
		if key != "" {
			if _, err := config.ReplaceSecretKey(entry.KeyName(), key); err != nil {
				var oldValue *string
				if previous, ok := settings["providers.custom"]; ok {
					oldValue = &previous
				}
				_, _ = config.UpdateEditableUserSettingsIfMatch(updatedETag, map[string]*string{"providers.custom": oldValue})
				writeProblem(w, http.StatusInternalServerError, "provider not saved", "the API key could not be saved")
				return
			}
		}
		item, err := providerResponseItem(config.Resolve(), providerpreset.FromCustom(entry))
		if err != nil {
			writeProblem(w, http.StatusInternalServerError, "providers unavailable", "provider credential status could not be read")
			return
		}
		writeJSON(w, http.StatusCreated, item)
		return
	}
	writeProblem(w, http.StatusPreconditionFailed, "settings changed", "reload settings before adding a provider")
}

func (s *server) handleProviderItem(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodPut:
		s.handleProviderUpdate(w, r)
	case http.MethodDelete:
		s.handleProviderDelete(w, r)
	default:
		w.Header().Set("Allow", "PUT, DELETE")
		writeProblem(w, http.StatusMethodNotAllowed, "method not allowed", "use PUT or DELETE")
	}
}

func (s *server) handleProviderUpdate(w http.ResponseWriter, r *http.Request) {
	if !s.requireAdmin(w, r) {
		return
	}
	id := strings.TrimSpace(r.PathValue("provider"))
	if isBuiltInProvider(id) {
		writeProblem(w, http.StatusConflict, "built-in provider", "built-in providers cannot be changed")
		return
	}
	mediaType, _, mediaErr := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if mediaErr != nil || mediaType != "application/json" {
		writeProblem(w, http.StatusUnsupportedMediaType, "unsupported media type", "use application/json")
		return
	}
	var input struct {
		Name     string `json:"name"`
		BaseURL  string `json:"baseURL"`
		Protocol string `json:"protocol"`
	}
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 12<<10))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&input); err != nil {
		writeProblem(w, http.StatusBadRequest, "invalid provider", "provide a name, baseURL, and protocol")
		return
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		writeProblem(w, http.StatusBadRequest, "invalid provider", "provide one JSON object")
		return
	}
	name, err := validateProviderName(input.Name)
	if err != nil {
		writeProblem(w, http.StatusBadRequest, "invalid provider name", err.Error())
		return
	}
	protocol, err := validateProviderProtocol(input.Protocol)
	if err != nil {
		writeProblem(w, http.StatusBadRequest, "invalid provider protocol", err.Error())
		return
	}
	baseURL, err := config.NormalizeProviderURL(input.BaseURL, protocol)
	if err != nil {
		writeProblem(w, http.StatusBadRequest, "invalid provider URL", err.Error())
		return
	}
	for attempt := 0; attempt < 2; attempt++ {
		settings, etag, err := config.ReadEditableUserSettings()
		if err != nil {
			writeProblem(w, http.StatusInternalServerError, "settings unavailable", "user settings could not be read")
			return
		}
		customs := config.DecodeCustomProviders(settings["providers.custom"])
		index := -1
		for i, c := range customs {
			if c.ID == id {
				index = i
				break
			}
		}
		if index < 0 {
			writeProblem(w, http.StatusNotFound, "unknown provider", "no custom provider named "+id)
			return
		}
		old := customs[index]
		presets := providerpreset.WithCustom(customs)
		if existing, ok := providerpreset.ForURL(presets, baseURL); ok && existing.ID != id {
			writeProblem(w, http.StatusConflict, "already listed", fmt.Sprintf("this URL is already listed as %s", existing.Name))
			return
		}
		updated := old
		updated.Name = name
		updated.BaseURL = baseURL
		updated.Protocol = protocol
		next := append([]config.CustomProvider{}, customs...)
		next[index] = updated
		encoded, err := config.EncodeCustomProviders(next)
		if err != nil {
			writeProblem(w, http.StatusInternalServerError, "provider not saved", "custom provider list could not be encoded")
			return
		}
		cfgBefore := config.Resolve()
		oldPreset := providerpreset.FromCustom(old)
		inUse := providerInUse(cfgBefore, oldPreset)
		changes := map[string]*string{"providers.custom": &encoded}
		if inUse {
			baseURLValue := baseURL
			changes["base_url"] = &baseURLValue
		}
		_, err = config.UpdateEditableUserSettingsIfMatch(etag, changes)
		if err != nil {
			if errors.Is(err, config.ErrUserSettingsConflict) && attempt == 0 {
				continue
			}
			if errors.Is(err, config.ErrUserSettingsConflict) {
				writeProblem(w, http.StatusPreconditionFailed, "settings changed", "reload settings before updating a provider")
				return
			}
			writeProblem(w, http.StatusInternalServerError, "settings unavailable", "custom provider could not be saved")
			return
		}
		baseChanged := !config.SameProviderURL(old.BaseURL, baseURL)
		hostChanged := providerSchemeHost(old.BaseURL) != providerSchemeHost(baseURL)
		if hostChanged {
			if _, err := config.RemoveSecretKeys(old.KeyName(), 0); err != nil {
				writeProblem(w, http.StatusInternalServerError, "key not removed", "the stored API key could not be removed")
				return
			}
		}
		if baseChanged || old.Protocol != protocol {
			_ = model.DropList(id)
		}
		if inUse && baseChanged {
			_ = s.st.PinSessionModels(r.Context(), id)
		}
		item, err := providerResponseItem(config.Resolve(), providerpreset.FromCustom(updated))
		if err != nil {
			writeProblem(w, http.StatusInternalServerError, "providers unavailable", "provider credential status could not be read")
			return
		}
		writeJSON(w, http.StatusOK, item)
		return
	}
	writeProblem(w, http.StatusPreconditionFailed, "settings changed", "reload settings before updating a provider")
}

func (s *server) handleProviderDelete(w http.ResponseWriter, r *http.Request) {
	if !s.requireAdmin(w, r) {
		return
	}
	id := strings.TrimSpace(r.PathValue("provider"))
	if isBuiltInProvider(id) {
		writeProblem(w, http.StatusConflict, "built-in provider", "built-in providers cannot be removed")
		return
	}
	for attempt := 0; attempt < 2; attempt++ {
		settings, etag, err := config.ReadEditableUserSettings()
		if err != nil {
			writeProblem(w, http.StatusInternalServerError, "settings unavailable", "user settings could not be read")
			return
		}
		customs := config.DecodeCustomProviders(settings["providers.custom"])
		index := -1
		for i, c := range customs {
			if c.ID == id {
				index = i
				break
			}
		}
		if index < 0 {
			writeProblem(w, http.StatusNotFound, "unknown provider", "no custom provider named "+id)
			return
		}
		old := customs[index]
		cfgBefore := config.Resolve()
		oldPreset := providerpreset.FromCustom(old)
		inUse := providerInUse(cfgBefore, oldPreset)
		if inUse {
			for _, other := range providerpreset.WithCustom(customs) {
				if other.ID == id {
					continue
				}
				keys, err := config.KeyPool(other.KeyName)
				if err != nil {
					writeProblem(w, http.StatusInternalServerError, "providers unavailable", "provider credential status could not be read")
					return
				}
				if providerConnected(cfgBefore, other, len(keys)) {
					writeProblem(w, http.StatusConflict, "provider in use", "choose a default model from another provider before removing this provider")
					return
				}
			}
		}
		next := make([]config.CustomProvider, 0, len(customs)-1)
		for i, c := range customs {
			if i != index {
				next = append(next, c)
			}
		}
		encoded, err := config.EncodeCustomProviders(next)
		if err != nil {
			writeProblem(w, http.StatusInternalServerError, "provider not removed", "custom provider list could not be encoded")
			return
		}
		changes := map[string]*string{"providers.custom": &encoded}
		if inUse {
			changes["base_url"] = nil
			changes["model"] = nil
		}
		_, err = config.UpdateEditableUserSettingsIfMatch(etag, changes)
		if err != nil {
			if errors.Is(err, config.ErrUserSettingsConflict) && attempt == 0 {
				continue
			}
			if errors.Is(err, config.ErrUserSettingsConflict) {
				writeProblem(w, http.StatusPreconditionFailed, "settings changed", "reload settings before removing a provider")
				return
			}
			writeProblem(w, http.StatusInternalServerError, "settings unavailable", "custom provider could not be removed")
			return
		}
		if _, err := config.RemoveSecretKeys(old.KeyName(), 0); err != nil {
			writeProblem(w, http.StatusInternalServerError, "key not removed", "the stored API key could not be removed")
			return
		}
		_ = model.DropList(id)
		w.WriteHeader(http.StatusNoContent)
		return
	}
	writeProblem(w, http.StatusPreconditionFailed, "settings changed", "reload settings before removing a provider")
}

func (s *server) handleProviderSetup(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPut {
		w.Header().Set("Allow", http.MethodPut)
		writeProblem(w, http.StatusMethodNotAllowed, "method not allowed", "use PUT")
		return
	}
	if !s.requireAdmin(w, r) {
		return
	}
	if !secureCredentialTransport(s, r) {
		writeProblem(w, http.StatusBadRequest, "secure connection required", "provider keys may be submitted only over local IPC, loopback HTTP, or HTTPS")
		return
	}
	match := strings.TrimSpace(r.Header.Get("If-Match"))
	if match == "" {
		writeProblem(w, http.StatusPreconditionRequired, "precondition required", "reload settings and provide their ETag in If-Match")
		return
	}
	var input struct {
		Provider string `json:"provider"`
		APIKey   string `json:"apiKey"`
	}
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 12<<10))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&input); err != nil {
		writeProblem(w, http.StatusBadRequest, "invalid provider setup", "provide a provider and API key")
		return
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		writeProblem(w, http.StatusBadRequest, "invalid provider setup", "provide one JSON object")
		return
	}
	preset, ok := providerpreset.Find(strings.TrimSpace(input.Provider))
	if !ok || preset.Model == "" {
		writeProblem(w, http.StatusBadRequest, "unsupported provider", "choose a listed provider")
		return
	}
	key := strings.TrimSpace(input.APIKey)
	if key == "" || len(key) > 8<<10 || strings.ContainsAny(key, "\r\n") {
		writeProblem(w, http.StatusBadRequest, "invalid API key", "the API key must be a single non-empty line no longer than 8 KiB")
		return
	}
	mediaType, _, mediaErr := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if mediaErr != nil || mediaType != "application/json" {
		writeProblem(w, http.StatusUnsupportedMediaType, "unsupported media type", "use application/json")
		return
	}

	oldCfg := config.Resolve()
	previous, currentETag, err := config.ReadEditableUserSettings()
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "settings unavailable", "user settings could not be read")
		return
	}
	if currentETag != match {
		writeProblem(w, http.StatusPreconditionFailed, "settings changed", "reload settings before connecting a provider")
		return
	}
	baseURL, modelID := preset.BaseURL, preset.Model
	updatedETag, err := config.UpdateEditableUserSettingsIfMatch(match, map[string]*string{
		"base_url": &baseURL,
		"model":    &modelID,
	})
	if err != nil {
		if errors.Is(err, config.ErrUserSettingsConflict) {
			writeProblem(w, http.StatusPreconditionFailed, "settings changed", "reload settings before connecting a provider")
			return
		}
		writeProblem(w, http.StatusInternalServerError, "settings unavailable", "provider defaults could not be saved")
		return
	}
	if _, err := config.ReplaceSecretKey(preset.KeyName, key); err != nil {
		rollback := make(map[string]*string, 2)
		for _, field := range []string{"base_url", "model"} {
			if value, exists := previous[field]; exists {
				copyValue := value
				rollback[field] = &copyValue
			} else {
				rollback[field] = nil
			}
		}
		if _, rollbackErr := config.UpdateEditableUserSettingsIfMatch(updatedETag, rollback); rollbackErr != nil {
			writeProblem(w, http.StatusInternalServerError, "provider setup incomplete", "the key was not saved and provider defaults could not be rolled back; reload settings before continuing")
			return
		}
		writeProblem(w, http.StatusInternalServerError, "provider setup failed", "provider defaults were rolled back because the API key could not be saved")
		return
	}
	if !config.SameProviderURL(oldCfg.BaseURL, preset.BaseURL) {
		s.pinSessionsForProviderChange(r.Context(), oldCfg.BaseURL)
	}
	w.Header().Set("ETag", updatedETag)
	writeJSON(w, http.StatusOK, map[string]any{"provider": preset.ID, "keyConfigured": true})
}

func (s *server) pinSessionsForProviderChange(ctx context.Context, oldBaseURL string) {
	preset, ok := providerpreset.InUse(config.Config{BaseURL: oldBaseURL})
	if !ok {
		return
	}
	eligible := preset.Custom
	if !eligible {
		keys, err := config.KeyPool(preset.KeyName)
		eligible = err == nil && len(keys) > 0
	}
	if eligible {
		_ = s.st.PinSessionModels(ctx, preset.ID)
	}
}

// handleProviderKey stores or removes one provider's key. It never changes the
// default provider or model: connecting and choosing are separate decisions.
func (s *server) handleProviderKey(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPut && r.Method != http.MethodDelete {
		w.Header().Set("Allow", "PUT, DELETE")
		writeProblem(w, http.StatusMethodNotAllowed, "method not allowed", "use PUT or DELETE")
		return
	}
	if !s.requireAdmin(w, r) {
		return
	}
	preset, ok := providerpreset.Find(r.PathValue("provider"))
	if !ok {
		writeProblem(w, http.StatusNotFound, "unknown provider", "choose a listed provider")
		return
	}
	if r.Method == http.MethodDelete {
		s.removeProviderKey(w, preset)
		return
	}
	if !secureCredentialTransport(s, r) {
		writeProblem(w, http.StatusBadRequest, "secure connection required", "provider keys may be submitted only over local IPC, loopback HTTP, or HTTPS")
		return
	}
	var input struct {
		APIKey string `json:"apiKey"`
	}
	if !decodeSingleJSONObject(w, r, 12<<10, "invalid provider key", "provide one API key", &input) {
		return
	}
	key, err := readSingleLineAPIKey(input.APIKey, true)
	if err != nil {
		writeProblem(w, http.StatusBadRequest, "invalid API key", err.Error())
		return
	}
	if !config.PlainHTTPAllowed(preset.BaseURL) {
		writeProblem(w, http.StatusBadRequest, "https required", "use an https provider URL for non-local hosts when saving an API key")
		return
	}
	if _, err := config.ReplaceSecretKey(preset.KeyName, key); err != nil {
		writeProblem(w, http.StatusInternalServerError, "key not saved", "the API key could not be saved")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"provider": preset.ID, "keyConfigured": true})
}

// decodeSingleJSONObject checks the JSON content type and decodes one object
// with unknown fields rejected and a bounded body.
func decodeSingleJSONObject(w http.ResponseWriter, r *http.Request, maxBytes int64, title, detail string, dst any) bool {
	mediaType, _, mediaErr := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if mediaErr != nil || mediaType != "application/json" {
		writeProblem(w, http.StatusUnsupportedMediaType, "unsupported media type", "use application/json")
		return false
	}
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBytes))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(dst); err != nil {
		writeProblem(w, http.StatusBadRequest, title, detail)
		return false
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		writeProblem(w, http.StatusBadRequest, title, "provide one JSON object")
		return false
	}
	return true
}

// readSingleLineAPIKey trims a key and rejects line breaks and oversized values.
func readSingleLineAPIKey(raw string, required bool) (string, error) {
	key := strings.TrimSpace(raw)
	if key == "" {
		if required {
			return "", errors.New("the API key must be a single non-empty line no longer than 8 KiB")
		}
		return "", nil
	}
	if len(key) > 8<<10 || strings.ContainsAny(key, "\r\n") {
		return "", errors.New("the API key must be a single non-empty line no longer than 8 KiB")
	}
	return key, nil
}

// removeProviderKey refuses to strand the provider in use while another key is
// stored: key lookup falls back to the default key, so the next request would
// send one provider's key to another provider's endpoint.
func (s *server) removeProviderKey(w http.ResponseWriter, preset providerpreset.Preset) {
	cfg := config.Resolve()
	if providerInUse(cfg, preset) {
		for _, other := range providerpreset.Available() {
			if other.ID == preset.ID {
				continue
			}
			keys, err := config.KeyPool(other.KeyName)
			if err != nil {
				writeProblem(w, http.StatusInternalServerError, "providers unavailable", "provider credential status could not be read")
				return
			}
			if providerConnected(cfg, other, len(keys)) {
				writeProblem(w, http.StatusConflict, "provider in use", "choose a default model from another provider before removing this key")
				return
			}
		}
	}
	if _, err := config.RemoveSecretKeys(preset.KeyName, 0); err != nil {
		writeProblem(w, http.StatusInternalServerError, "key not removed", "the API key could not be removed")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"provider": preset.ID, "keyConfigured": false})
}

// handleProviderCheck asks one provider for its model list with its own key,
// whether or not it is the provider in use. No prompt is sent.
func (s *server) handleProviderCheck(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		writeProblem(w, http.StatusMethodNotAllowed, "method not allowed", "use POST")
		return
	}
	preset, ok := providerpreset.Find(r.PathValue("provider"))
	if !ok {
		writeProblem(w, http.StatusNotFound, "unknown provider", "choose a listed provider")
		return
	}
	keys, err := config.KeyPool(preset.KeyName)
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "providers unavailable", "provider credential status could not be read")
		return
	}
	key := ""
	if len(keys) > 0 {
		key = keys[0]
	} else if cfg := config.Resolve(); providerInUse(cfg, preset) {
		key = cfg.APIKey
	}
	if key == "" && !preset.Custom {
		writeProblem(w, http.StatusConflict, "no API key", "save an API key for this provider first")
		return
	}
	if preset.KeyCheckURL != "" && key != "" {
		if err := verifyProviderKey(r.Context(), preset.KeyCheckURL, key); err != nil {
			writeProviderCheckFailure(w, preset, err, 0)
			return
		}
	}
	listed, err := fetchProviderModels(r.Context(), preset.BaseURL, key, preset.Model)
	if err != nil {
		status := providerErrorStatus(err)
		override := 0
		if status == http.StatusBadRequest && key != "" && preset.KeyCheckURL == "" {
			override = http.StatusUnauthorized
		}
		writeProviderCheckFailure(w, preset, err, override)
		return
	}
	if listed == nil {
		listed = []model.Listed{}
	}
	_ = model.SaveList(preset.ID, listed)
	ids := make([]string, 0, len(listed))
	for _, entry := range listed {
		if entry.ID != "" {
			ids = append(ids, entry.ID)
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"provider":    preset.ID,
		"ok":          true,
		"ids":         ids,
		"models":      listed,
		"keyVerified": key != "" && !preset.PublicList,
	})
}

var providerStatusPattern = regexp.MustCompile(`returned (\d{3})$`)

func providerErrorStatus(err error) int {
	if match := providerStatusPattern.FindStringSubmatch(err.Error()); match != nil {
		status, _ := strconv.Atoi(match[1])
		return status
	}
	return 0
}

// writeProviderCheckFailure answers 200: the check itself worked, and details of
// 5xx answers are withheld from clients, which would hide a rejected key.
// providerStatus is 0 when the provider did not answer.
func writeProviderCheckFailure(w http.ResponseWriter, preset providerpreset.Preset, err error, overrideStatus int) {
	status := overrideStatus
	if status == 0 {
		status = providerErrorStatus(err)
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"provider":       preset.ID,
		"ok":             false,
		"ids":            []string{},
		"models":         []model.Listed{},
		"providerStatus": status,
		"keyVerified":    false,
	})
}

var fetchProviderModels = model.FetchModels

var verifyProviderKey = func(ctx context.Context, endpoint, key string) error {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+key)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		// Same wording as the model list, so clients read one kind of rejection.
		return fmt.Errorf("models endpoint returned %d", resp.StatusCode)
	}
	return nil
}

func secureCredentialTransport(s *server, r *http.Request) bool {
	if r.TLS != nil || s.localIPC {
		return true
	}
	return net.ParseIP(strings.Trim(clientIP(r), "[]")).IsLoopback()
}

var directPresetModels = map[string]bool{
	"deepseek-flash": true, "gpt-6.1-sol": true,
	"claude-sonnet-5": true, "gemini-3.8-flash": true,
}

func staticCatalogModelItems() []map[string]any {
	items := make([]map[string]any, 0, len(model.All()))
	for _, m := range model.All() {
		items = append(items, map[string]any{
			"id": m.ID, "name": m.Name, "group": m.Group, "free": m.Free, "vision": m.Vision, "visionKnown": true,
			"provider": "commandcode", "providerName": "CreateCode",
		})
	}
	return items
}

func providerModelItems(cfg config.Config) []map[string]any {
	inUse, hasInUse := providerpreset.InUse(cfg)
	connected := make([]providerpreset.Preset, 0)
	for _, preset := range providerpreset.Available() {
		keys, err := config.KeyPool(preset.KeyName)
		if err != nil {
			continue
		}
		if providerConnected(cfg, preset, len(keys)) {
			connected = append(connected, preset)
		}
	}
	if len(connected) == 0 {
		return staticCatalogModelItems()
	}
	ordered := make([]providerpreset.Preset, 0, len(connected))
	if hasInUse {
		for _, entry := range connected {
			if entry.ID == inUse.ID {
				ordered = append(ordered, entry)
			}
		}
	}
	for _, entry := range connected {
		if hasInUse && entry.ID == inUse.ID {
			continue
		}
		ordered = append(ordered, entry)
	}
	items := make([]map[string]any, 0)
	for _, entry := range ordered {
		items = append(items, providerItemsFor(entry, hasInUse && entry.ID == inUse.ID)...)
	}
	return items
}

func providerItemsFor(preset providerpreset.Preset, inUse bool) []map[string]any {
	items := make([]map[string]any, 0)
	add := func(id, name, group string, free, vision, visionKnown bool, window int) {
		itemID := id
		if !inUse {
			itemID = providerpreset.Ref(preset.ID, id)
		}
		item := map[string]any{
			"id": itemID, "name": name, "group": group, "free": free, "vision": vision, "visionKnown": visionKnown,
			"provider": preset.ID, "providerName": preset.Name,
		}
		if window > 0 {
			item["contextWindow"] = window
		}
		items = append(items, item)
	}
	if preset.ID == "commandcode" {
		if cached, _, ok := model.List(preset.ID); ok {
			for _, listed := range cached {
				name := listed.Name
				if name == "" {
					name = listed.ID
				}
				group := preset.Name
				if catalogModel, ok := model.Resolve(listed.ID); ok {
					name = catalogModel.Name
					group = catalogModel.Group
					if !listed.VisionKnown {
						listed.Vision, listed.VisionKnown = catalogModel.Vision, true
					}
				}
				add(listed.ID, name, group, listed.Free, listed.Vision, listed.VisionKnown, listed.ContextWindow)
			}
			return items
		}
		for _, m := range model.All() {
			if directPresetModels[m.ID] {
				continue
			}
			add(m.ID, m.Name, m.Group, m.Free, m.Vision, true, 0)
		}
		return items
	}
	if cached, _, ok := model.List(preset.ID); ok {
		for _, listed := range cached {
			name := listed.Name
			if name == "" {
				name = listed.ID
			}
			add(listed.ID, name, preset.Name, listed.Free, listed.Vision, listed.VisionKnown, listed.ContextWindow)
		}
		return items
	}
	if preset.Model != "" {
		name := preset.ModelName
		free, vision, visionKnown := false, false, false
		if catalogModel, ok := model.Resolve(preset.Model); ok {
			if name == "" {
				name = catalogModel.Name
			}
			free = catalogModel.Free
			vision, visionKnown = catalogModel.Vision, true
		}
		if name == "" {
			name = preset.Model
		}
		add(preset.Model, name, preset.Name, free, vision, visionKnown, 0)
	}
	return items
}
