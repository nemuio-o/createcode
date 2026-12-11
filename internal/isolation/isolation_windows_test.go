//go:build windows

package isolation

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/nemuio-o/createcode/internal/worktree"
)

func TestRunUsesIndependentCloneAndPreservesSourceAndKeptWork(t *testing.T) {
	base, err := os.MkdirTemp(os.TempDir(), "cci-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(base) })
	source := filepath.Join(base, "source")
	initIsolationRepo(t, source)
	isolateRoot := filepath.Join(base, "isolates")
	t.Setenv("CREATECODE_ISOLATE_ROOT", isolateRoot)
	sourceHead := isolationGit(t, source, "rev-parse", "HEAD")
	sourceStatus := isolationGit(t, source, "status", "--porcelain")

	result, err := Run(context.Background(), source, Options{
		Name:    "ephemeral",
		Command: "echo isolated-output > result.txt & type result.txt",
	})
	if err != nil {
		t.Fatalf("ephemeral isolate run: %v (stdout=%q stderr=%q)", err, result.Result.Stdout, result.Result.Stderr)
	}
	if result.IsError() || !result.Created || !result.Cleaned || !result.Result.AppContainerEnforced {
		t.Fatalf("ephemeral result = %+v", result)
	}
	if !strings.Contains(result.Output(), "isolated-output") {
		t.Fatalf("isolated command output = %q", result.Output())
	}
	if _, err := os.Stat(result.Path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("ephemeral clone remains at %s: %v", result.Path, err)
	}
	if got := isolationGit(t, source, "rev-parse", "HEAD"); got != sourceHead {
		t.Fatalf("source HEAD changed: got %s want %s", got, sourceHead)
	}
	if got := isolationGit(t, source, "status", "--porcelain"); got != sourceStatus {
		t.Fatalf("source status changed: got %q want %q", got, sourceStatus)
	}
	if _, err := os.Stat(filepath.Join(source, "result.txt")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("isolated output leaked into source: %v", err)
	}

	denied, err := Run(context.Background(), source, Options{
		Name:    "source-read-denied",
		Command: "type \"" + filepath.Join(source, "source.txt") + "\"",
	})
	if err != nil {
		t.Fatalf("source read denial setup: %v (stderr=%q)", err, denied.Result.Stderr)
	}
	if !denied.IsError() || strings.Contains(denied.Output(), "host-only") || !denied.Cleaned {
		t.Fatalf("source was readable or clone was not cleaned: %+v output=%q", denied, denied.Output())
	}

	kept, err := Run(context.Background(), source, Options{Name: "kept", Command: "echo preserved > kept.txt", Keep: true})
	if err != nil || kept.IsError() || !kept.Created || kept.Cleaned {
		t.Fatalf("keep run = %+v, err=%v", kept, err)
	}
	if data, err := os.ReadFile(filepath.Join(kept.Path, "kept.txt")); err != nil || !strings.Contains(string(data), "preserved") {
		t.Fatalf("kept clone output = %q, err=%v", data, err)
	}
	reused, err := Run(context.Background(), source, Options{Name: "kept", Command: "echo next-run"})
	if err != nil || reused.IsError() || reused.Created || reused.Cleaned {
		t.Fatalf("reuse run = %+v, err=%v", reused, err)
	}
	if _, err := os.Stat(reused.Path); err != nil {
		t.Fatalf("pre-existing kept clone was deleted: %v", err)
	}
	if err := worktree.RemoveIsolatedClone(isolateRoot, source, "kept"); err != nil {
		t.Fatalf("remove test clone: %v", err)
	}
}

func TestRunRejectsSourceAsReadableBeforeCreatingClone(t *testing.T) {
	base, err := os.MkdirTemp(os.TempDir(), "cci-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(base) })
	source := filepath.Join(base, "source")
	initIsolationRepo(t, source)
	isolateRoot := filepath.Join(base, "isolates")
	t.Setenv("CREATECODE_ISOLATE_ROOT", isolateRoot)

	_, err = Run(context.Background(), source, Options{
		Name:          "invalid-read-root",
		Command:       "echo should-not-run",
		AllowReadDirs: []string{source},
	})
	if !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("Run error = %v, want ErrInvalidInput", err)
	}
	clonePath, err := worktree.IsolatedClonePath(isolateRoot, source, "invalid-read-root")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(clonePath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("invalid read root created a clone: %v", err)
	}
}

func TestIsolateCrossProcessLockWaitsAndHonorsCancellation(t *testing.T) {
	firstRelease, err := acquirePlatformIsolateLock(context.Background(), "cross-process-lock-test")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Millisecond)
	defer cancel()
	waiting := make(chan error, 1)
	go func() {
		_, err := acquirePlatformIsolateLock(ctx, "cross-process-lock-test")
		waiting <- err
	}()
	if err := <-waiting; !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("waiting named lock error=%v, want context deadline", err)
	}
	firstRelease()

	ctx, cancel = context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	waiting = make(chan error, 1)
	go func() {
		release, err := acquirePlatformIsolateLock(ctx, "cross-process-lock-test")
		if release != nil {
			release()
		}
		waiting <- err
	}()
	if err := <-waiting; err != nil {
		t.Fatalf("named lock remained held after release: %v", err)
	}
}

func initIsolationRepo(t *testing.T, root string) {
	t.Helper()
	if err := os.MkdirAll(root, 0o700); err != nil {
		t.Fatal(err)
	}
	isolationGit(t, root, "init")
	isolationGit(t, root, "config", "user.name", "Isolation fixture")
	isolationGit(t, root, "config", "user.email", "isolation@example.invalid")
	if err := os.WriteFile(filepath.Join(root, "source.txt"), []byte("host-only\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	isolationGit(t, root, "add", "source.txt")
	isolationGit(t, root, "commit", "-m", "fixture")
}

func isolationGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	output, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v in %s: %v: %s", args, dir, err, output)
	}
	return strings.TrimSpace(string(output))
}
