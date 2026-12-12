package workspacetrust

import "testing"

func IsolateForTest(t testing.TB) string {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	t.Setenv("USERPROFILE", dir)
	t.Setenv("APPDATA", dir)
	t.Setenv("XDG_CONFIG_HOME", dir)
	return dir
}

func TrustForTest(t testing.TB, root string) {
	t.Helper()
	IsolateForTest(t)
	if err := Set(root, true); err != nil {
		t.Fatalf("trust %s: %v", root, err)
	}
}
