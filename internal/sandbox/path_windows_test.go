//go:build windows

package sandbox

import (
	"os"
	"path/filepath"
	"testing"
)

// readablePathDirs must keep only directories every app package can already
// read and execute, so adding them to PATH never needs an ACL change.
func TestReadablePathDirsKeepsOnlyAppPackageReadableDirs(t *testing.T) {
	systemRoot := os.Getenv("SystemRoot")
	if systemRoot == "" {
		t.Skip("SystemRoot is unset")
	}
	system32 := filepath.Join(systemRoot, "System32")
	private := t.TempDir() // under the user profile: not readable by app packages
	got := readablePathDirs([]string{system32, private, "relative\\bin", "", filepath.Join(private, "missing")})
	if len(got) != 1 || !samePath(got[0], system32) {
		t.Fatalf("readablePathDirs = %v, want only %s", got, system32)
	}
}

func samePath(a, b string) bool {
	ia, errA := os.Stat(a)
	ib, errB := os.Stat(b)
	return errA == nil && errB == nil && os.SameFile(ia, ib)
}
