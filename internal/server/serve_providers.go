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
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/nemuio-o/createcode/internal/config"
	"github.com/nemuio-o/createcode/internal/model"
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

// providerInUse reports whether the server's effective endpoint is this preset.
func providerInUse(cfg config.Config, preset providerpreset.Preset) bool {
	return strings.TrimRight(cfg.BaseURL, "/") == strings.TrimRight(preset.BaseURL, "/")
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
	mediaType, _, mediaErr := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if mediaErr != nil || mediaType != "application/json" {
		writeProblem(w, http.StatusUnsupportedMediaType, "unsupported media type", "use application/json")
		return
	}
	var input struct {
		APIKey string `json:"apiKey"`
	}
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 12<<10))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&input); err != nil {
		writeProblem(w, http.StatusBadRequest, "invalid provider key", "provide one API key")
		return
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		writeProblem(w, http.StatusBadRequest, "invalid provider key", "provide one JSON object")
		return
	}
	key := strings.TrimSpace(input.APIKey)
	if key == "" || len(key) > 8<<10 || strings.ContainsAny(key, "\r\n") {
		writeProblem(w, http.StatusBadRequest, "invalid API key", "the API key must be a single non-empty line no longer than 8 KiB")
		return
	}
	if _, err := config.ReplaceSecretKey(preset.KeyName, key); err != nil {
		writeProblem(w, http.StatusInternalServerError, "key not saved", "the API key could not be saved")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"provider": preset.ID, "keyConfigured": true})
}

// removeProviderKey refuses to strand the provider in use while another key is
// stored: key lookup falls back to the default key, so the next request would
// send one provider's key to another provider's endpoint.
func (s *server) removeProviderKey(w http.ResponseWriter, preset providerpreset.Preset) {
	if providerInUse(config.Resolve(), preset) {
		for _, other := range providerpreset.All() {
			if other.ID == preset.ID {
				continue
			}
			keys, err := config.KeyPool(other.KeyName)
			if err != nil {
				writeProblem(w, http.StatusInternalServerError, "providers unavailable", "provider credential status could not be read")
				return
			}
			if len(keys) > 0 {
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
	if key == "" {
		writeProblem(w, http.StatusConflict, "no API key", "save an API key for this provider first")
		return
	}
	if preset.KeyCheckURL != "" {
		if err := verifyProviderKey(r.Context(), preset.KeyCheckURL, key); err != nil {
			writeProviderCheckFailure(w, preset, err)
			return
		}
	}
	ids, err := fetchProviderModels(r.Context(), preset.BaseURL, key, preset.Model)
	if err != nil {
		writeProviderCheckFailure(w, preset, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"provider": preset.ID, "ok": true, "ids": ids})
}

var providerStatusPattern = regexp.MustCompile(`returned (\d{3})$`)

// writeProviderCheckFailure answers 200: the check itself worked, and details of
// 5xx answers are withheld from clients, which would hide a rejected key.
// providerStatus is 0 when the provider did not answer.
func writeProviderCheckFailure(w http.ResponseWriter, preset providerpreset.Preset, err error) {
	status := 0
	if match := providerStatusPattern.FindStringSubmatch(err.Error()); match != nil {
		status, _ = strconv.Atoi(match[1])
	}
	writeJSON(w, http.StatusOK, map[string]any{"provider": preset.ID, "ok": false, "ids": []string{}, "providerStatus": status})
}

var fetchProviderModels = model.FetchIDsForModel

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
