package server

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/nemuio-o/createcode/internal/config"
)

var editableSettingsFields = map[string]string{
	"model":          "model",
	"baseURL":        "base_url",
	"budgetTokens":   "budget.tokens",
	"budgetSteps":    "budget.steps",
	"maxConcurrency": "serve.max_concurrency",
}

// behaviourSettingsFields are the desktop behaviour switches added to
// /api/v1/settings. They are typed (not plain strings) in the request body.
var behaviourSettingsFields = map[string]string{
	"desktopControl":     "desktop.control",
	"desktopAllowedApps": "desktop.allowed_apps",
	"keepAwake":          "keep_awake",
	"editorCommand":      "editor.command",
	"handoverFiles":      "handover.files",
	"folderModes":        "folder_modes",
	"searxngURL":         "searxng.url",
}

func (s *server) writeSettingsResponse(w http.ResponseWriter, r *http.Request) {
	cfg := config.Resolve()
	devCommand := ""
	if cfg.DevCommand != "" {
		devCommand = "(set)"
	}
	stored, etag, err := config.ReadEditableUserSettings()
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "settings unavailable", "user settings could not be read")
		return
	}
	userValues := make(map[string]any, len(editableSettingsFields))
	for field, key := range editableSettingsFields {
		value, ok := stored[key]
		if !ok {
			userValues[field] = nil
			continue
		}
		if key == "base_url" {
			userValues[field] = sanitizeURL(value)
		} else {
			userValues[field] = value
		}
	}
	_, authenticated := authFrom(r.Context())
	canEdit := !authenticated || authFromAdmin(r)
	behaviour, err := config.SettingsFor(workspaceRoot(r))
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "settings unavailable", "stored settings are invalid")
		return
	}
	w.Header().Set("ETag", etag)
	writeJSON(w, http.StatusOK, map[string]any{
		"baseURL":            sanitizeURL(cfg.BaseURL),
		"model":              cfg.Model,
		"profile":            cfg.Profile,
		"maxConcurrency":     s.maxConcurrency(),
		"budgetTokens":       cfg.BudgetTokens,
		"budgetSteps":        cfg.BudgetSteps,
		"devCommand":         devCommand,
		"devPort":            cfg.DevPort,
		"serveAuth":          cfg.ServeAuth,
		"apiKeySet":          cfg.APIKey != "",
		"tokenSet":           cfg.ServeToken != "",
		"userConfig":         userValues,
		"canEditUserConfig":  canEdit,
		"desktopControl":     behaviour.DesktopControl,
		"desktopAllowedApps": behaviour.DesktopAllowedApps,
		"keepAwake":          behaviour.KeepAwake,
		"editorCommand":      behaviour.EditorCommand,
		"handoverFiles":      behaviour.HandoverFiles,
		"folderModes":        behaviour.FolderModes,
		"searxngURL":         behaviour.SearxngURL,
		"configSources": map[string]string{
			"baseURL":        config.SettingSourceFor("", "base_url", "CREATECODE_BASE_URL"),
			"model":          config.SettingSourceFor("", "model", "CREATECODE_MODEL"),
			"profile":        config.SettingSourceFor("", "profile", "CREATECODE_PROFILE"),
			"maxConcurrency": config.SettingSourceFor("", "serve.max_concurrency", "CREATECODE_SERVE_MAX_CONCURRENCY"),
			"budgetTokens":   config.SettingSourceFor("", "budget.tokens", "CREATECODE_BUDGET"),
			"budgetSteps":    config.SettingSourceFor("", "budget.steps", "CREATECODE_STEPS"),
		},
	})
}

func authFromAdmin(r *http.Request) bool {
	info, ok := authFrom(r.Context())
	return ok && info.scopes["admin"]
}

func (s *server) handleUserSettingsUpdate(w http.ResponseWriter, r *http.Request) {
	if !s.requireAdmin(w, r) {
		return
	}
	expectedETag := strings.TrimSpace(r.Header.Get("If-Match"))
	if expectedETag == "" {
		writeProblem(w, http.StatusPreconditionRequired, "precondition required", "reload settings and provide their ETag in If-Match")
		return
	}
	changes, err := decodeUserSettingsUpdate(w, r)
	if err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			writeProblem(w, http.StatusRequestEntityTooLarge, "settings too large", "the settings update exceeds 16 KiB")
		} else {
			writeProblem(w, http.StatusBadRequest, "invalid settings", err.Error())
		}
		return
	}
	if _, err := config.UpdateEditableUserSettingsIfMatch(expectedETag, changes); err != nil {
		if errors.Is(err, config.ErrUserSettingsConflict) {
			writeProblem(w, http.StatusPreconditionFailed, "settings changed", "Reload settings before saving again.")
			return
		}
		writeProblem(w, http.StatusInternalServerError, "settings unavailable", "user settings could not be saved")
		return
	}
	s.writeSettingsResponse(w, r)
}

func decodeUserSettingsUpdate(w http.ResponseWriter, r *http.Request) (map[string]*string, error) {
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10))
	var fields map[string]json.RawMessage
	if err := decoder.Decode(&fields); err != nil {
		return nil, err
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return nil, errors.New("expected one JSON settings object")
	}
	if len(fields) == 0 {
		return nil, errors.New("provide at least one editable setting")
	}
	changes := make(map[string]*string, len(fields))
	for field, raw := range fields {
		key, ok := editableSettingsFields[field]
		if !ok {
			if bkey, ok := behaviourSettingsFields[field]; ok {
				value, err := decodeBehaviourSetting(field, raw)
				if err != nil {
					return nil, err
				}
				changes[bkey] = value
				continue
			}
			return nil, fmt.Errorf("setting %q cannot be edited here", field)
		}
		raw = bytes.TrimSpace(raw)
		if bytes.Equal(raw, []byte("null")) {
			changes[key] = nil
			continue
		}
		var value string
		switch field {
		case "model", "baseURL":
			if err := json.Unmarshal(raw, &value); err != nil {
				return nil, fmt.Errorf("%s must be a string or null", field)
			}
			value = strings.TrimSpace(value)
			if field == "model" {
				if value == "" || utf8.RuneCountInString(value) > 256 || hasControlCharacters(value) {
					return nil, errors.New("model must contain 1 to 256 printable characters")
				}
			} else if err := validateEditableBaseURL(value); err != nil {
				return nil, err
			}
		case "budgetTokens", "budgetSteps", "maxConcurrency":
			var number int64
			if err := json.Unmarshal(raw, &number); err != nil {
				return nil, fmt.Errorf("%s must be an integer or null", field)
			}
			if number < 0 || (field == "maxConcurrency" && number == 0) {
				return nil, fmt.Errorf("%s is outside the supported range", field)
			}
			if number > int64(int(^uint(0)>>1)) {
				return nil, fmt.Errorf("%s is outside the supported range", field)
			}
			value = strconv.FormatInt(number, 10)
		}
		changes[key] = &value
	}
	if err := validateBehaviourChanges(changes); err != nil {
		return nil, err
	}
	return changes, nil
}

// decodeBehaviourSetting validates and encodes one typed behaviour setting into
// the config file's string form. A null removes the stored value.
func decodeBehaviourSetting(field string, raw json.RawMessage) (*string, error) {
	raw = bytes.TrimSpace(raw)
	if bytes.Equal(raw, []byte("null")) {
		return nil, nil
	}
	switch field {
	case "desktopControl", "keepAwake":
		var b bool
		if err := json.Unmarshal(raw, &b); err != nil {
			return nil, fmt.Errorf("%s must be a boolean or null", field)
		}
		value := "false"
		if b {
			value = "true"
		}
		return &value, nil
	case "editorCommand":
		var value string
		if err := json.Unmarshal(raw, &value); err != nil {
			return nil, fmt.Errorf("%s must be a string or null", field)
		}
		value = strings.TrimSpace(value)
		if err := config.ValidateEditorCommand(value); err != nil {
			return nil, err
		}
		return &value, nil
	case "desktopAllowedApps", "handoverFiles":
		var list []string
		if err := json.Unmarshal(raw, &list); err != nil {
			return nil, fmt.Errorf("%s must be an array of strings or null", field)
		}
		clean := make([]string, 0, len(list))
		for _, item := range list {
			item = strings.TrimSpace(item)
			if item == "" {
				continue
			}
			if hasControlCharacters(item) {
				return nil, fmt.Errorf("%s contains an invalid value", field)
			}
			clean = append(clean, item)
		}
		data, err := json.Marshal(clean)
		if err != nil {
			return nil, fmt.Errorf("%s could not be encoded", field)
		}
		value := string(data)
		return &value, nil
	case "folderModes":
		var modes map[string]string
		if err := json.Unmarshal(raw, &modes); err != nil {
			return nil, fmt.Errorf("%s must be an object of folder to mode or null", field)
		}
		data, err := json.Marshal(modes)
		if err != nil {
			return nil, fmt.Errorf("%s could not be encoded", field)
		}
		value := string(data)
		return &value, nil
	case "searxngURL":
		var value string
		if err := json.Unmarshal(raw, &value); err != nil {
			return nil, fmt.Errorf("%s must be a string or null", field)
		}
		value = strings.TrimSpace(value)
		return &value, nil
	}
	return nil, fmt.Errorf("setting %q cannot be edited here", field)
}

// validateBehaviourChanges applies the config validation rules to the merged
// behaviour values before anything is written.
func validateBehaviourChanges(changes map[string]*string) error {
	candidate := config.Settings{}
	if v := changes["desktop.control"]; v != nil {
		candidate.DesktopControl = *v == "true"
	}
	if v := changes["keep_awake"]; v != nil {
		candidate.KeepAwake = *v == "true"
	}
	if v := changes["editor.command"]; v != nil {
		candidate.EditorCommand = *v
	}
	if v := changes["handover.files"]; v != nil {
		if err := json.Unmarshal([]byte(*v), &candidate.HandoverFiles); err != nil {
			return fmt.Errorf("handoverFiles is invalid")
		}
	}
	if v := changes["folder_modes"]; v != nil {
		if err := json.Unmarshal([]byte(*v), &candidate.FolderModes); err != nil {
			return fmt.Errorf("folderModes is invalid")
		}
	}
	if v := changes["searxng.url"]; v != nil {
		candidate.SearxngURL = *v
	}
	return candidate.Validate()
}

func validateEditableBaseURL(value string) error {
	if value == "" || hasControlCharacters(value) {
		return errors.New("provider endpoint must be an absolute HTTP or HTTPS URL")
	}
	parsed, err := url.ParseRequestURI(value)
	if err != nil || parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") {
		return errors.New("provider endpoint must be an absolute HTTP or HTTPS URL")
	}
	if parsed.User != nil || parsed.RawQuery != "" || parsed.ForceQuery || parsed.Fragment != "" {
		return errors.New("provider endpoint must not contain credentials, query parameters, or a fragment")
	}
	return nil
}

func hasControlCharacters(value string) bool {
	for _, r := range value {
		if r < 0x20 || r == 0x7f {
			return true
		}
	}
	return false
}
