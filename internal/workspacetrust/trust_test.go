package workspacetrust

import (
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

func mkdir(t *testing.T, parts ...string) string {
	t.Helper()
	p := filepath.Join(parts...)
	if err := os.MkdirAll(p, 0o755); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestUntrustedByDefault(t *testing.T) {
	IsolateForTest(t)
	repo := mkdir(t, t.TempDir(), "repo")
	if IsTrusted(repo) {
		t.Fatal("a folder with no decision must run in Restricted Mode")
	}
}

func TestParentTrustIsInheritedAndChildRevokeWins(t *testing.T) {
	IsolateForTest(t)
	base := t.TempDir()
	parent := mkdir(t, base, "work")
	child := mkdir(t, parent, "repo")
	sibling := mkdir(t, base, "work-other")
	if err := Set(parent, true); err != nil {
		t.Fatal(err)
	}
	d := Check(child)
	if !d.Trusted || !d.Inherited {
		t.Fatalf("child should inherit parent trust: %+v", d)
	}
	if IsTrusted(sibling) {
		t.Fatal("a sibling whose name shares a prefix must not inherit trust")
	}
	if err := Set(child, false); err != nil {
		t.Fatal(err)
	}
	if IsTrusted(child) {
		t.Fatal("an explicit revoke on the child must override the trusted parent")
	}
	if err := Forget(child); err != nil {
		t.Fatal(err)
	}
	if !IsTrusted(child) {
		t.Fatal("forgetting the child decision should fall back to the parent")
	}
}

func TestTrustFollowsSymlinkTarget(t *testing.T) {
	IsolateForTest(t)
	base := t.TempDir()
	real := mkdir(t, base, "real")
	link := filepath.Join(base, "link")
	if err := os.Symlink(real, link); err != nil {
		t.Skip("symlinks unavailable:", err)
	}
	if err := Set(real, true); err != nil {
		t.Fatal(err)
	}
	if !IsTrusted(link) {
		t.Fatal("a symlink to a trusted folder should resolve to the same decision")
	}
}

func TestRefusesFilesystemRoot(t *testing.T) {
	IsolateForTest(t)
	root := filepath.VolumeName(t.TempDir()) + string(filepath.Separator)
	if err := Set(root, true); err != ErrFilesystemRoot {
		t.Fatalf("Set(%q) = %v, want ErrFilesystemRoot", root, err)
	}
}

func TestCorruptStoreFailsClosedAndBlocksWrites(t *testing.T) {
	IsolateForTest(t)
	repo := t.TempDir()
	if err := Set(repo, true); err != nil {
		t.Fatal(err)
	}
	path, _ := StorePath()
	if err := os.WriteFile(path, []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	d := Check(repo)
	if d.Trusted || d.Error == "" {
		t.Fatalf("a corrupt store must fail closed with an error: %+v", d)
	}
	if err := Set(repo, true); err == nil {
		t.Fatal("writing over a corrupt store must be refused")
	}
}

func TestRepositoryCannotShipItsOwnTrust(t *testing.T) {
	IsolateForTest(t)
	repo := t.TempDir()
	mkdir(t, repo, ".createcode")
	if err := os.WriteFile(filepath.Join(repo, ".createcode", "workspace-trust.json"),
		[]byte(`{"entries":[{"path":"`+filepath.ToSlash(Canonical(repo))+`","trusted":true}]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if IsTrusted(repo) {
		t.Fatal("trust must come only from the user config directory")
	}
}

func TestConcurrentWritesKeepEveryEntry(t *testing.T) {
	IsolateForTest(t)
	base := t.TempDir()
	var wg sync.WaitGroup
	errs := make(chan error, 8)
	for i := 0; i < 8; i++ {
		dir := mkdir(t, base, string(rune('a'+i)))
		wg.Add(1)
		go func() {
			defer wg.Done()
			errs <- Set(dir, true)
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	entries, err := List()
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 8 {
		t.Fatalf("lost updates: got %d entries, want 8", len(entries))
	}
}

func TestStaleLockIsEvicted(t *testing.T) {
	IsolateForTest(t)
	path, _ := StorePath()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	lock := path + ".lock"
	if err := os.WriteFile(lock, []byte("someone-else"), 0o600); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-2 * lockStale)
	if err := os.Chtimes(lock, old, old); err != nil {
		t.Fatal(err)
	}
	if err := Set(t.TempDir(), true); err != nil {
		t.Fatalf("a stale lock should be evicted: %v", err)
	}
}
