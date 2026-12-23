package testenv

import "testing"

// IsolateHome points the home and config folders at an empty one, so a test never reads the settings
// of whoever runs it.
func IsolateHome(t testing.TB) string {
	t.Helper()
	home := t.TempDir()
	for _, name := range []string{"HOME", "USERPROFILE", "APPDATA", "XDG_CONFIG_HOME"} {
		t.Setenv(name, home)
	}
	DisableGoTelemetry(t)
	return home
}
