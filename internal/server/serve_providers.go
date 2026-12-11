package server

import (
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net"
	"net/http"
	"strings"

	"github.com/nemuio-o/createcode/internal/config"
	"github.com/nemuio-o/createcode/internal/providerpreset"
)

func (s *server) handleProviderPresets(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		writeProblem(w, http.StatusMethodNotAllowed, "method not allowed", "use GET")
		return
	}
	items := providerpreset.All()
	response := make([]map[string]any, 0, len(items))
	for _, preset := range items {
		keys, err := config.KeyPool(preset.KeyName)
		if err != nil {
			writeProblem(w, http.StatusInternalServerError, "providers unavailable", "provider credential status could not be read")
			return
		}
		response = append(response, map[string]any{
			"id": preset.ID, "name": preset.Name, "baseURL": preset.BaseURL,
			"model": preset.Model, "modelName": preset.ModelName, "keyURL": preset.KeyURL, "keyConfigured": len(keys) > 0,
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": response})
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
	if !ok {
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
	w.Header().Set("ETag", updatedETag)
	writeJSON(w, http.StatusOK, map[string]any{"provider": preset.ID, "keyConfigured": true})
}

func secureCredentialTransport(s *server, r *http.Request) bool {
	if r.TLS != nil || s.localIPC {
		return true
	}
	return net.ParseIP(strings.Trim(clientIP(r), "[]")).IsLoopback()
}
