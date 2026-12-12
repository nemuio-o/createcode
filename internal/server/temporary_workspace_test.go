package server

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
)

func TestEnsureTemporaryWorkspaceRejectsTraversalAndSymlinks(t *testing.T) {
	root := filepath.Join(t.TempDir(), "managed")
	if err := ensureTemporaryWorkspace(root, "ses_0123456789abcdef"); err != nil {
		t.Fatal(err)
	}
	if err := ensureTemporaryWorkspace(root, "../outside"); err == nil {
		t.Fatal("accepted a path traversal identity")
	}

	outside := t.TempDir()
	link := filepath.Join(root, "ses_fedcba9876543210")
	createDirectoryLink(t, outside, link)
	if err := ensureTemporaryWorkspace(root, "ses_fedcba9876543210"); err == nil {
		t.Fatal("accepted a linked session workspace")
	}
}

func TestEnsureTemporaryWorkspaceRejectsSymlinkedRoot(t *testing.T) {
	base := t.TempDir()
	target := t.TempDir()
	root := filepath.Join(base, "linked-root")
	createDirectoryLink(t, target, root)
	if err := ensureTemporaryWorkspace(root, "ses_0123456789abcdef"); err == nil {
		t.Fatal("accepted a linked workspace root")
	}
}

func createDirectoryLink(t *testing.T, target, path string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		if output, err := exec.Command("cmd", "/c", "mklink", "/J", path, target).CombinedOutput(); err != nil {
			t.Skipf("directory junction creation unavailable: %v %s", err, output)
		}
		t.Cleanup(func() { _ = os.Remove(path) })
		return
	}
	if err := os.Symlink(target, path); err != nil {
		t.Skipf("directory symlink creation unavailable: %v", err)
	}
	t.Cleanup(func() { _ = os.Remove(path) })
}
