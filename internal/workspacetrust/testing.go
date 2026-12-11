package workspacetrust

import "testing"

// IsolateForTest points the user config directory at a fresh temporary folder
// so a test never reads or writes the real trust store.
func IsolateForTest(t testing.TB) string {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	t.Setenv("USERPROFILE", dir)
	t.Setenv("APPDATA", dir)
	t.Setenv("XDG_CONFIG_HOME", dir)
	return dir
}

// TrustForTest isolates the store and trusts root, for tests that exercise
// repository configuration that Restricted Mode would otherwise ignore.
func TrustForTest(t testing.TB, root string) {
	t.Helper()
	IsolateForTest(t)
	if err := Set(root, true); err != nil {
		t.Fatalf("trust %s: %v", root, err)
	}
}
