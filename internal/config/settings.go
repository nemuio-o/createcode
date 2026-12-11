package config

// Settings are the user-adjustable behaviour switches shared by the server and
// the tools. They are stored as ordinary key/value lines in the same user (and
// project) config file that already holds the provider settings, so no new file
// or database table is introduced. The desktop settings endpoint exposes these
// later; the tools read them through SettingsFor.

import (
	"encoding/json"
	"fmt"
	"net/url"
	"runtime"
	"strings"
)

// Settings is the typed form of the user behaviour settings.
type Settings struct {
	// DesktopControl enables the desktop tool; it is off by default.
	DesktopControl bool `json:"desktopControl"`
	// DesktopAllowedApps limits the desktop tool to these executables.
	DesktopAllowedApps []string `json:"desktopAllowedApps"`
	// KeepAwake keeps the machine from sleeping while a run is active.
	KeepAwake bool `json:"keepAwake"`
	// EditorCommand is the command used to open a file in an editor.
	EditorCommand string `json:"editorCommand"`
	// HandoverFiles are the files written by the handover feature.
	HandoverFiles []string `json:"handoverFiles"`
	// FolderModes maps a folder path to its default execution mode.
	FolderModes map[string]string `json:"folderModes"`
	// SearxngURL overrides the SEARXNG_URL environment variable.
	SearxngURL string `json:"searxngURL"`
}

// DefaultSettings returns the settings in effect when nothing is configured.
func DefaultSettings() Settings {
	return Settings{
		DesktopControl:     false,
		DesktopAllowedApps: []string{},
		KeepAwake:          false,
		EditorCommand:      "",
		HandoverFiles:      []string{"HANDOFF.md"},
		FolderModes:        map[string]string{},
		SearxngURL:         "",
	}
}

// SettingsFor reads the merged user and project config for dir and returns the
// typed settings. Unknown values that would make a dangerous setting ambiguous
// are rejected by Validate rather than silently coerced.
func SettingsFor(dir string) (Settings, error) {
	file := readConfigFile(dir)
	s := DefaultSettings()
	s.DesktopControl = truthy(file["desktop.control"])
	s.DesktopAllowedApps = cleanList(splitExternalList(file["desktop.allowed_apps"]))
	s.KeepAwake = truthy(file["keep_awake"])
	s.EditorCommand = strings.TrimSpace(file["editor.command"])
	if v := strings.TrimSpace(file["handover.files"]); v != "" {
		if list := cleanList(splitExternalList(v)); len(list) > 0 {
			s.HandoverFiles = list
		}
	}
	s.FolderModes = parseFolderModes(file["folder_modes"])
	s.SearxngURL = strings.TrimSpace(file["searxng.url"])
	if err := s.Validate(); err != nil {
		return s, err
	}
	return s, nil
}

// Validate rejects settings that could turn into command injection or an
// ambiguous mode.
func (s Settings) Validate() error {
	if err := ValidateEditorCommand(s.EditorCommand); err != nil {
		return err
	}
	for path, mode := range s.FolderModes {
		if strings.TrimSpace(path) == "" {
			return fmt.Errorf("folderModes: a folder path must not be empty")
		}
		if strings.ContainsRune(path, 0) {
			return fmt.Errorf("folderModes: folder path %q contains a NUL", path)
		}
		if !ValidMode(mode) {
			return fmt.Errorf("folderModes: %q is not a valid mode for %q (want ask, plan, build, architect, classify, or bypass)", mode, path)
		}
	}
	for _, f := range s.HandoverFiles {
		if err := validateRelativeSettingPath(f); err != nil {
			return fmt.Errorf("handoverFiles: %w", err)
		}
	}
	if strings.TrimSpace(s.SearxngURL) != "" {
		u, err := url.Parse(strings.TrimSpace(s.SearxngURL))
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			return fmt.Errorf("searxngURL must be an http or https URL")
		}
	}
	return nil
}

// ValidateEditorCommand rejects shell metacharacters so the configured editor
// command cannot chain a second command.
func ValidateEditorCommand(cmd string) error {
	cmd = strings.TrimSpace(cmd)
	if cmd == "" {
		return nil
	}
	if strings.ContainsAny(cmd, "\r\n") {
		return fmt.Errorf("editorCommand must not contain a newline")
	}
	if i := strings.IndexAny(cmd, ";&|><"); i >= 0 {
		return fmt.Errorf("editorCommand must not contain shell metacharacters (; & | > <); found %q", string(cmd[i]))
	}
	return nil
}

// validModes are the execution modes from internal/agent and internal/approval.
// The aliases match those packages' normalization.
var validModes = map[string]bool{
	"ask": true, "plan": true, "build": true, "architect": true,
	"classify": true, "bypass": true,
	"act": true, "code": true, "yolo": true,
}

// ValidMode reports whether mode is a known execution mode.
func ValidMode(mode string) bool { return validModes[strings.ToLower(strings.TrimSpace(mode))] }

// parseFolderModes reads a JSON object, or "path=mode" pairs separated by
// commas, semicolons, or newlines.
func parseFolderModes(raw string) map[string]string {
	out := map[string]string{}
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return out
	}
	if strings.HasPrefix(raw, "{") {
		var m map[string]string
		if json.Unmarshal([]byte(raw), &m) == nil {
			for k, v := range m {
				out[strings.TrimSpace(k)] = strings.TrimSpace(v)
			}
			return out
		}
	}
	for _, part := range strings.FieldsFunc(raw, func(r rune) bool { return r == ',' || r == ';' || r == '\n' }) {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		path, mode, ok := strings.Cut(part, "=")
		if !ok {
			continue
		}
		out[strings.TrimSpace(path)] = strings.TrimSpace(mode)
	}
	return out
}

func cleanList(list []string) []string {
	out := make([]string, 0, len(list))
	for _, v := range list {
		if v = strings.TrimSpace(v); v != "" {
			out = append(out, v)
		}
	}
	return out
}

// validateRelativeSettingPath refuses absolute paths and ".." escapes.
func validateRelativeSettingPath(p string) error {
	p = strings.TrimSpace(p)
	if p == "" {
		return fmt.Errorf("a file path must not be empty")
	}
	if strings.ContainsRune(p, 0) {
		return fmt.Errorf("path %q contains a NUL", p)
	}
	norm := strings.ReplaceAll(p, "\\", "/")
	if strings.HasPrefix(norm, "/") || (len(norm) >= 2 && norm[1] == ':') {
		return fmt.Errorf("%q must be relative to the workspace", p)
	}
	for _, seg := range strings.Split(norm, "/") {
		if seg == ".." {
			return fmt.Errorf("%q must not contain ..", p)
		}
	}
	return nil
}

// --- convenience getters ------------------------------------------------

// DesktopControl reports whether the desktop tool is enabled.
func DesktopControl(dir string) bool { s, _ := SettingsFor(dir); return s.DesktopControl }

// DesktopAllowedApps returns the desktop tool's allow-list.
func DesktopAllowedApps(dir string) []string { s, _ := SettingsFor(dir); return s.DesktopAllowedApps }

// KeepAwake reports whether runs should prevent sleep.
func KeepAwake(dir string) bool { s, _ := SettingsFor(dir); return s.KeepAwake }

// EditorCommand returns the configured editor command.
func EditorCommand(dir string) string { s, _ := SettingsFor(dir); return s.EditorCommand }

// HandoverFiles returns the configured handover file list.
func HandoverFiles(dir string) []string { s, _ := SettingsFor(dir); return s.HandoverFiles }

// FolderModes returns the folder-to-mode map.
func FolderModes(dir string) map[string]string { s, _ := SettingsFor(dir); return s.FolderModes }

// ModeForFolder returns the configured default mode for the most specific
// folder that contains cwd, or "" when no configured folder matches. A folder
// matches when cwd equals it or is below it. Paths are compared after
// normalizing separators to '/', and case-insensitively on Windows.
func ModeForFolder(cwd string) string {
	s, err := SettingsFor(cwd)
	if err != nil {
		return ""
	}
	return MostSpecificFolderMode(s.FolderModes, cwd)
}

// MostSpecificFolderMode selects the mode of the longest configured folder that
// contains cwd. The comparison rules are those of ModeForFolder.
func MostSpecificFolderMode(modes map[string]string, cwd string) string {
	target := normalizeFolderPath(cwd)
	if target == "" {
		return ""
	}
	bestPath := ""
	bestMode := ""
	for folder, mode := range modes {
		norm := normalizeFolderPath(folder)
		if norm == "" {
			continue
		}
		if target != norm && !strings.HasPrefix(target, strings.TrimSuffix(norm, "/")+"/") {
			continue
		}
		if len(norm) > len(bestPath) {
			bestPath = norm
			bestMode = mode
		}
	}
	return bestMode
}

// normalizeFolderPath converts a path to forward slashes with no trailing
// separator and folds case on Windows.
func normalizeFolderPath(path string) string {
	path = strings.TrimSpace(path)
	if path == "" {
		return ""
	}
	path = strings.ReplaceAll(path, "\\", "/")
	for strings.Contains(path, "//") {
		path = strings.ReplaceAll(path, "//", "/")
	}
	if len(path) > 1 {
		path = strings.TrimRight(path, "/")
	}
	if runtime.GOOS == "windows" {
		path = strings.ToLower(path)
	}
	return path
}

// SearxngURL returns the configured SearXNG URL.
func SearxngURL(dir string) string { s, _ := SettingsFor(dir); return s.SearxngURL }
