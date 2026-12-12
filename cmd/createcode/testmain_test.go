package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/nemuio-o/createcode/internal/testenv"
)

func TestMain(m *testing.M) {
	os.Setenv("CREATECODE_PLUGIN_ROOTS", "")
	os.Setenv("CREATECODE_SKILL_ROOTS", "")
	os.Exit(m.Run())
}

func isolateHomeDir(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("APPDATA", filepath.Join(home, "appdata"))
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, "config"))
	testenv.DisableGoTelemetry(t)
	return home
}

func writeServeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}
