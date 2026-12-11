package config

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// writeUserConfig points the user config at a temp file with the given body.
func writeUserConfig(t *testing.T, body string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config")
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CREATECODE_USER_CONFIG", path)
	return path
}

func TestSettingsDefaults(t *testing.T) {
	writeUserConfig(t, "")
	s, err := SettingsFor(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if s.DesktopControl || s.KeepAwake {
		t.Fatalf("desktopControl and keepAwake must default to false: %+v", s)
	}
	if len(s.DesktopAllowedApps) != 0 {
		t.Fatalf("DesktopAllowedApps = %v, want empty", s.DesktopAllowedApps)
	}
	if len(s.HandoverFiles) != 1 || s.HandoverFiles[0] != "HANDOFF.md" {
		t.Fatalf("HandoverFiles = %v, want [HANDOFF.md]", s.HandoverFiles)
	}
	if len(s.FolderModes) != 0 || s.EditorCommand != "" || s.SearxngURL != "" {
		t.Fatalf("defaults = %+v", s)
	}
}

func TestSettingsParsed(t *testing.T) {
	writeUserConfig(t, strings.Join([]string{
		"desktop.control = true",
		`desktop.allowed_apps = ["notepad", "code.exe"]`,
		"keep_awake = true",
		"editor.command = code -g",
		`handover.files = ["HANDOFF.md", "docs/NOTES.md"]`,
		`folder_modes = {"/work/a": "build", "/work/b": "plan"}`,
		"searxng.url = http://127.0.0.1:8080",
	}, "\n"))
	dir := t.TempDir()
	s, err := SettingsFor(dir)
	if err != nil {
		t.Fatal(err)
	}
	if !s.DesktopControl || !s.KeepAwake {
		t.Fatalf("booleans = %+v", s)
	}
	if len(s.DesktopAllowedApps) != 2 || s.DesktopAllowedApps[0] != "notepad" || s.DesktopAllowedApps[1] != "code.exe" {
		t.Fatalf("DesktopAllowedApps = %v", s.DesktopAllowedApps)
	}
	if s.EditorCommand != "code -g" {
		t.Fatalf("EditorCommand = %q", s.EditorCommand)
	}
	if len(s.HandoverFiles) != 2 || s.HandoverFiles[1] != "docs/NOTES.md" {
		t.Fatalf("HandoverFiles = %v", s.HandoverFiles)
	}
	if s.FolderModes["/work/a"] != "build" || s.FolderModes["/work/b"] != "plan" {
		t.Fatalf("FolderModes = %v", s.FolderModes)
	}
	if s.SearxngURL != "http://127.0.0.1:8080" {
		t.Fatalf("SearxngURL = %q", s.SearxngURL)
	}

	// Getters read the same values.
	if !DesktopControl(dir) || KeepAwake(dir) != true || EditorCommand(dir) != "code -g" {
		t.Fatalf("getters do not match: %v", s)
	}
	if got := HandoverFiles(dir); len(got) != 2 {
		t.Fatalf("HandoverFiles getter = %v", got)
	}
	if SearxngURL(dir) != "http://127.0.0.1:8080" {
		t.Fatalf("SearxngURL getter = %q", SearxngURL(dir))
	}
}

func TestSettingsRejectsBadEditorCommand(t *testing.T) {
	for _, bad := range []string{"rm -rf / ; echo x", "code && rm x", "code | tee", "code > out", "code < in"} {
		if err := ValidateEditorCommand(bad); err == nil {
			t.Errorf("editorCommand %q should be refused", bad)
		}
	}
	if err := ValidateEditorCommand("code -g"); err != nil {
		t.Fatalf("safe command refused: %v", err)
	}
}

func TestSettingsRejectsBadModeAndURL(t *testing.T) {
	writeUserConfig(t, `folder_modes = {"/x": "nuke"}`+"\n")
	if _, err := SettingsFor(t.TempDir()); err == nil || !strings.Contains(err.Error(), "valid mode") {
		t.Fatalf("bad mode err = %v", err)
	}

	writeUserConfig(t, "searxng.url = ftp://example.com\n")
	if _, err := SettingsFor(t.TempDir()); err == nil {
		t.Fatal("non-http searxng.url should be refused")
	}
}

func TestSettingsRejectsHandoverEscape(t *testing.T) {
	writeUserConfig(t, `handover.files = ["../outside.md"]`+"\n")
	if _, err := SettingsFor(t.TempDir()); err == nil {
		t.Fatal("handover file with .. should be refused")
	}
}

func TestMostSpecificFolderMode(t *testing.T) {
	modes := map[string]string{
		"/work":       "plan",
		"/work/app":   "build",
		"/work/app/x": "architect",
		"/other":      "ask",
	}
	cases := []struct {
		cwd  string
		want string
	}{
		{"/work/app", "build"},
		{"/work/app/sub", "build"},
		{"/work/app/x", "architect"},
		{"/work/app/x/deep", "architect"},
		{"/work/apple", "plan"},
		{"/work", "plan"},
		{"/otherplace", ""},
		{"/none", ""},
		{"", ""},
	}
	for _, c := range cases {
		if got := MostSpecificFolderMode(modes, c.cwd); got != c.want {
			t.Errorf("MostSpecificFolderMode(%q) = %q, want %q", c.cwd, got, c.want)
		}
	}
}

func TestMostSpecificFolderModeNormalizesSeparatorsAndCase(t *testing.T) {
	// Separators are normalized on every platform.
	if got := MostSpecificFolderMode(map[string]string{`C:\Work\App\`: "build"}, `C:/Work/App/src`); got != "build" {
		t.Fatalf("separator match = %q, want build", got)
	}
	// Case folding only applies on Windows.
	got := MostSpecificFolderMode(map[string]string{`C:\Work\App`: "build"}, `c:/work/app/src`)
	want := ""
	if runtime.GOOS == "windows" {
		want = "build"
	}
	if got != want {
		t.Fatalf("case match = %q, want %q", got, want)
	}
}

func TestModeForFolderReadsSettings(t *testing.T) {
	writeUserConfig(t, `folder_modes = {"/proj": "build"}`+"\n")
	if got := ModeForFolder("/proj/sub"); got != "build" {
		t.Fatalf("ModeForFolder = %q, want build", got)
	}
	if got := ModeForFolder("/elsewhere"); got != "" {
		t.Fatalf("ModeForFolder = %q, want empty", got)
	}
}

func TestValidMode(t *testing.T) {
	for _, ok := range []string{"ask", "plan", "build", "architect", "classify", "bypass", "BUILD"} {
		if !ValidMode(ok) {
			t.Errorf("%q should be valid", ok)
		}
	}
	if ValidMode("nuke") {
		t.Fatal("nuke should be invalid")
	}
}
