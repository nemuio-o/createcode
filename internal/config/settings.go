package config

import (
	"encoding/json"
	"fmt"
	"net/url"
	"runtime"
	"strings"
)

type Settings struct {
	DesktopControl bool `json:"desktopControl"`

	DesktopAllowedApps []string `json:"desktopAllowedApps"`

	KeepAwake bool `json:"keepAwake"`

	EditorCommand string `json:"editorCommand"`

	HandoverFiles []string `json:"handoverFiles"`

	FolderModes map[string]string `json:"folderModes"`

	SearxngURL string `json:"searxngURL"`
}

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

var validModes = map[string]bool{
	"ask": true, "plan": true, "build": true, "architect": true,
	"classify": true, "bypass": true,
	"act": true, "code": true, "yolo": true,
}

func ValidMode(mode string) bool { return validModes[strings.ToLower(strings.TrimSpace(mode))] }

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

func DesktopControl(dir string) bool { s, _ := SettingsFor(dir); return s.DesktopControl }

func DesktopAllowedApps(dir string) []string { s, _ := SettingsFor(dir); return s.DesktopAllowedApps }

func KeepAwake(dir string) bool { s, _ := SettingsFor(dir); return s.KeepAwake }

func EditorCommand(dir string) string { s, _ := SettingsFor(dir); return s.EditorCommand }

func HandoverFiles(dir string) []string { s, _ := SettingsFor(dir); return s.HandoverFiles }

func FolderModes(dir string) map[string]string { s, _ := SettingsFor(dir); return s.FolderModes }

func ModeForFolder(cwd string) string {
	s, err := SettingsFor(cwd)
	if err != nil {
		return ""
	}
	return MostSpecificFolderMode(s.FolderModes, cwd)
}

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

func SearxngURL(dir string) string { s, _ := SettingsFor(dir); return s.SearxngURL }

// UserSearchProvider returns the saved search service from the user config
// only, so a project config cannot choose it.
func UserSearchProvider() string {
	return strings.TrimSpace(readConfigFileAt(UserConfigPath())["search.provider"])
}
