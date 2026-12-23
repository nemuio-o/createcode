package server

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
	"time"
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

func TestRemoveTemporaryWorkspace(t *testing.T) {
	root := filepath.Join(t.TempDir(), "managed")
	id := "ses_0123456789abcdef"
	if err := ensureTemporaryWorkspace(root, id); err != nil {
		t.Fatal(err)
	}
	folder := filepath.Join(root, id)
	if err := os.WriteFile(filepath.Join(folder, "file.txt"), []byte("content"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := removeTemporaryWorkspace(root, id); err != nil {
		t.Fatalf("removeTemporaryWorkspace: %v", err)
	}
	if _, err := os.Lstat(folder); !os.IsNotExist(err) {
		t.Fatalf("workspace folder still present: %v", err)
	}
	if info, err := os.Stat(root); err != nil || !info.IsDir() {
		t.Fatalf("managed root removed: %v", err)
	}
	if err := removeTemporaryWorkspace(root, id); err != nil {
		t.Fatalf("remove missing workspace: %v", err)
	}
}

func TestRemoveTemporaryWorkspaceRefusesLinksAndBadIDs(t *testing.T) {
	root := filepath.Join(t.TempDir(), "managed")
	if err := os.MkdirAll(root, 0o700); err != nil {
		t.Fatal(err)
	}
	outside := t.TempDir()
	marker := filepath.Join(outside, "keep.txt")
	if err := os.WriteFile(marker, []byte("keep"), 0o600); err != nil {
		t.Fatal(err)
	}
	linkID := "ses_fedcba9876543210"
	createDirectoryLink(t, outside, filepath.Join(root, linkID))
	if err := removeTemporaryWorkspace(root, linkID); err == nil {
		t.Fatal("removed a linked workspace")
	}
	if _, err := os.Stat(marker); err != nil {
		t.Fatalf("link target damaged: %v", err)
	}

	fileID := "ses_1111111111111111"
	if err := os.WriteFile(filepath.Join(root, fileID), []byte("not a dir"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := removeTemporaryWorkspace(root, fileID); err == nil {
		t.Fatal("removed a non-directory workspace")
	}
	if _, err := os.Stat(filepath.Join(root, fileID)); err != nil {
		t.Fatalf("regular file removed: %v", err)
	}

	for _, bad := range []string{"", "ses_0123456789abcde", "ses_0123456789ABCDEF", "../outside", "ses_0123456789abcdeg"} {
		if err := removeTemporaryWorkspace(root, bad); err == nil {
			t.Fatalf("accepted invalid workspace id %q", bad)
		}
	}

	linkedRoot := filepath.Join(t.TempDir(), "linked-root")
	targetRoot := t.TempDir()
	createDirectoryLink(t, targetRoot, linkedRoot)
	if err := removeTemporaryWorkspace(linkedRoot, "ses_0123456789abcdef"); err == nil {
		t.Fatal("accepted a linked workspace root")
	}
	if _, err := os.Stat(targetRoot); err != nil {
		t.Fatalf("linked root target damaged: %v", err)
	}
}

func TestOrphanTemporaryWorkspaceFolders(t *testing.T) {
	root := filepath.Join(t.TempDir(), "managed")
	if err := ensureTemporaryWorkspace(root, "ses_1111111111111111"); err != nil {
		t.Fatal(err)
	}
	if err := ensureTemporaryWorkspace(root, "ses_2222222222222222"); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "not-a-session"), 0o700); err != nil {
		t.Fatal(err)
	}
	outside := t.TempDir()
	createDirectoryLink(t, outside, filepath.Join(root, "ses_3333333333333333"))
	// The folder of a thread that is being deleted right now is left to that delete.
	if err := ensureTemporaryWorkspace(root, "ses_4444444444444444"); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-2 * orphanWorkspaceMinAge)
	for _, name := range []string{"ses_1111111111111111", "ses_2222222222222222", "not-a-session"} {
		if err := os.Chtimes(filepath.Join(root, name), old, old); err != nil {
			t.Fatal(err)
		}
	}
	// An old folder can belong to a thread that is stored in another database.
	if err := ensureTemporaryWorkspace(root, "ses_5555555555555555"); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(filepath.Join(root, "ses_5555555555555555"), old, old); err != nil {
		t.Fatal(err)
	}
	orphans, err := OrphanTemporaryWorkspaceFolders(root, map[string]bool{
		"ses_2222222222222222": true, "ses_3333333333333333": true, "ses_4444444444444444": true, "not-a-session": true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(orphans) != 1 || orphans[0] != "ses_2222222222222222" {
		t.Fatalf("orphans = %v, want only ses_2222222222222222", orphans)
	}
}
