// Package isolation runs shell commands in independent repository clones under
// the strict platform sandbox. It never falls back to a linked worktree or a
// normal-privilege process.
package isolation

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"

	"github.com/nemuio-o/createcode/internal/sandbox"
	"github.com/nemuio-o/createcode/internal/tool"
	"github.com/nemuio-o/createcode/internal/worktree"
)

var ErrInvalidInput = errors.New("isolate: invalid input")

type Options struct {
	Name          string
	Command       string
	Keep          bool
	AllowReadDirs []string
}

type Outcome struct {
	Path          string
	Created       bool
	Cleaned       bool
	AllowReadDirs []string
	Result        sandbox.Result
}

func (o Outcome) IsError() bool {
	return o.Result.TimedOut || o.Result.ExitCode != 0
}

func (o Outcome) Output() string {
	var parts []string
	if value := strings.TrimRight(o.Result.Stdout, "\r\n"); value != "" {
		parts = append(parts, value)
	}
	if value := strings.TrimRight(o.Result.Stderr, "\r\n"); value != "" {
		parts = append(parts, value)
	}
	if o.Result.TimedOut {
		parts = append([]string{"TIMEOUT; the isolated process tree was terminated."}, parts...)
	}
	if o.Result.StdoutTruncated || o.Result.StderrTruncated {
		parts = append(parts, "... (captured output was truncated)")
	}
	if o.Result.CaptureIncomplete {
		parts = append(parts, "... (process output capture was incomplete)")
	}
	return strings.Join(parts, "\n")
}

type isolateLock struct {
	token chan struct{}
	refs  int // holders and waiters; entry is removed when the count reaches zero.
}

var isolateLockRegistry = struct {
	sync.Mutex
	items map[string]*isolateLock
}{items: make(map[string]*isolateLock)}

// Run creates or reuses a managed independent clone, then runs the requested
// command through Windows AppContainer. All executions with the same source
// root and name are serialized. Unsupported platforms fail before any clone is
// created.
func Run(ctx context.Context, sourceRoot string, options Options) (out Outcome, err error) {
	if runtime.GOOS != "windows" {
		return out, sandbox.ErrUnsupported
	}
	name := strings.TrimSpace(options.Name)
	if name == "" {
		name = "isolate"
	}
	if strings.TrimSpace(options.Command) == "" {
		return out, fmt.Errorf("%w: command is required", ErrInvalidInput)
	}
	root, err := worktree.DefaultIsolatedCloneRoot()
	if err != nil {
		return out, err
	}
	source, err := worktree.RepoRoot(ctx, sourceRoot)
	if err != nil {
		return out, err
	}
	clonePath, err := worktree.IsolatedClonePath(root, source, name)
	if err != nil {
		return out, fmt.Errorf("%w: %v", ErrInvalidInput, err)
	}
	lockKey := filepath.Clean(clonePath)
	if runtime.GOOS == "windows" {
		lockKey = strings.ToLower(lockKey)
	}
	release, err := acquireIsolateLock(ctx, lockKey)
	if err != nil {
		return out, err
	}
	defer release()
	platformRelease, err := acquirePlatformIsolateLock(ctx, lockKey)
	if err != nil {
		return out, err
	}
	defer platformRelease()

	protectedRoots, err := worktree.SourceProtectedRoots(ctx, source)
	if err != nil {
		return out, err
	}
	readRoots, err := validateReadRoots(options.AllowReadDirs, protectedRoots, clonePath, root)
	if err != nil {
		return out, fmt.Errorf("%w: %v", ErrInvalidInput, err)
	}
	out.AllowReadDirs = append([]string(nil), readRoots...)
	clonePath, out.Created, err = worktree.PrepareIsolatedClone(ctx, root, source, name)
	if err != nil {
		return out, err
	}
	out.Path = clonePath
	defer func() {
		// A run without Keep may remove only the clone it created. A clone that
		// existed before this invocation can contain user work from an earlier
		// Keep=true run and must not be deleted implicitly.
		if options.Keep || !out.Created {
			return
		}
		if cleanupErr := worktree.RemoveIsolatedClone(root, source, name); cleanupErr != nil {
			err = errors.Join(err, fmt.Errorf("isolate clone cleanup: %w", cleanupErr))
			return
		}
		out.Cleaned = true
	}()

	systemRoot := os.Getenv("SystemRoot")
	if systemRoot == "" {
		systemRoot = os.Getenv("SYSTEMROOT")
	}
	if strings.TrimSpace(systemRoot) == "" {
		return out, errors.New("isolate: Windows SystemRoot is unavailable")
	}
	shell := filepath.Join(systemRoot, "System32", "cmd.exe")
	if info, statErr := os.Stat(shell); statErr != nil || !info.Mode().IsRegular() {
		return out, fmt.Errorf("isolate: Windows command shell is unavailable: %s (%v)", shell, statErr)
	}

	envAllowlist := tool.SanitizedEnvNames()
	profile := sandbox.Profile{
		Name:                "isolate-appcontainer",
		RequireAppContainer: true,
		AllowWriteDirs:      []string{clonePath},
		AllowReadDirs:       readRoots,
		DenyReadDirs:        protectedRoots,
		EnvAllowlist:        envAllowlist,
		KillOnClose:         true,
	}
	out.Result, err = sandbox.RunWindowsShellAt(ctx, profile, clonePath, shell, options.Command)
	return out, err
}

func acquireIsolateLock(ctx context.Context, key string) (func(), error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	isolateLockRegistry.Lock()
	lock := isolateLockRegistry.items[key]
	if lock == nil {
		lock = &isolateLock{token: make(chan struct{}, 1)}
		isolateLockRegistry.items[key] = lock
	}
	lock.refs++
	isolateLockRegistry.Unlock()

	select {
	case lock.token <- struct{}{}:
		if err := ctx.Err(); err != nil {
			<-lock.token
			releaseIsolateLockRef(key, lock)
			return nil, err
		}
		return func() {
			<-lock.token
			releaseIsolateLockRef(key, lock)
		}, nil
	case <-ctx.Done():
		releaseIsolateLockRef(key, lock)
		return nil, ctx.Err()
	}
}

func releaseIsolateLockRef(key string, lock *isolateLock) {
	isolateLockRegistry.Lock()
	defer isolateLockRegistry.Unlock()
	lock.refs--
	if lock.refs == 0 && isolateLockRegistry.items[key] == lock {
		delete(isolateLockRegistry.items, key)
	}
}

func validateReadRoots(requested, protectedRoots []string, clonePath, isolationRoot string) ([]string, error) {
	seen := make(map[string]bool, len(requested))
	roots := make([]string, 0, len(requested))
	for _, requestedRoot := range requested {
		requestedRoot = strings.TrimSpace(requestedRoot)
		if requestedRoot == "" {
			return nil, errors.New("isolate: allowReadDirs contains an empty path")
		}
		if !filepath.IsAbs(requestedRoot) {
			return nil, fmt.Errorf("isolate: allowReadDirs path must be absolute: %q", requestedRoot)
		}
		abs, err := filepath.Abs(requestedRoot)
		if err != nil {
			return nil, fmt.Errorf("isolate: resolve allowReadDirs %q: %w", requestedRoot, err)
		}
		info, err := os.Stat(abs)
		if err != nil {
			return nil, fmt.Errorf("isolate: allowReadDirs root %q: %w", abs, err)
		}
		if !info.IsDir() {
			return nil, fmt.Errorf("isolate: allowReadDirs path is not a directory: %s", abs)
		}
		resolved, err := filepath.EvalSymlinks(abs)
		if err != nil {
			return nil, fmt.Errorf("isolate: resolve allowReadDirs root %q: %w", abs, err)
		}
		if !samePath(abs, resolved) {
			return nil, fmt.Errorf("isolate: allowReadDirs root cannot traverse a symlink or junction: %s", abs)
		}
		for _, protected := range protectedRoots {
			if pathsOverlap(abs, protected) {
				return nil, fmt.Errorf("isolate: allowReadDirs root %q overlaps protected repository path %q", abs, protected)
			}
		}
		if pathsOverlap(abs, clonePath) || pathsOverlap(abs, isolationRoot) {
			return nil, fmt.Errorf("isolate: allowReadDirs root %q overlaps managed isolation data", abs)
		}
		key := filepath.Clean(abs)
		if runtime.GOOS == "windows" {
			key = strings.ToLower(key)
		}
		if !seen[key] {
			seen[key] = true
			roots = append(roots, abs)
		}
	}
	return roots, nil
}

func pathsOverlap(a, b string) bool {
	a, errA := filepath.Abs(a)
	b, errB := filepath.Abs(b)
	if errA != nil || errB != nil {
		return true
	}
	return pathWithin(a, b) || pathWithin(b, a)
}

func pathWithin(parent, child string) bool {
	parent, child = filepath.Clean(parent), filepath.Clean(child)
	if runtime.GOOS == "windows" {
		parent, child = strings.ToLower(parent), strings.ToLower(child)
	}
	rel, err := filepath.Rel(parent, child)
	if err != nil {
		return false
	}
	return rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)))
}

func samePath(a, b string) bool {
	a, b = filepath.Clean(a), filepath.Clean(b)
	if runtime.GOOS == "windows" {
		return strings.EqualFold(a, b)
	}
	return a == b
}

// GitExecutableDir returns the directory of the Git binary resolved by the
// current host PATH. Callers can use it as an explicit AllowReadDirs root when
// the isolated command needs Git; the root is never granted automatically.
func GitExecutableDir() (string, error) {
	path, err := exec.LookPath("git")
	if err != nil {
		return "", err
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	return filepath.Dir(abs), nil
}
