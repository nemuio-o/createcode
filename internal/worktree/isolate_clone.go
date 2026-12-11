package worktree

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

const isolateCloneMarkerVersion = 1

type isolateCloneMarker struct {
	Version    int    `json:"version"`
	Name       string `json:"name"`
	SourceRoot string `json:"source_root"`
	BaseCommit string `json:"base_commit"`
}

// DefaultIsolatedCloneRoot returns the per-user managed root for independent
// isolate clones. CREATECODE_ISOLATE_ROOT is intended for controlled test and
// portable deployments; the resulting path is still validated before use.
func DefaultIsolatedCloneRoot() (string, error) {
	if root := strings.TrimSpace(os.Getenv("CREATECODE_ISOLATE_ROOT")); root != "" {
		return filepath.Abs(root)
	}
	cache, err := os.UserCacheDir()
	if err != nil {
		return "", fmt.Errorf("isolate clone: user cache directory: %w", err)
	}
	return filepath.Join(cache, "CreateCode", "isolates"), nil
}

// IsolatedClonePath returns the managed path for one repository/name pair.
// It does not create directories.
func IsolatedClonePath(root, sourceRoot, name string) (string, error) {
	if err := validateName(name); err != nil {
		return "", err
	}
	base, err := filepath.Abs(root)
	if err != nil {
		return "", err
	}
	source, err := canonicalRepoRoot(context.Background(), sourceRoot)
	if err != nil {
		return "", err
	}
	if err := ValidateIsolatedCloneRoot(context.Background(), base, source); err != nil {
		return "", err
	}
	key := isolateRepoKey(source)
	repoDir := filepath.Join(base, key)
	dest := filepath.Join(repoDir, name)
	if !insideDir(repoDir, dest) {
		return "", fmt.Errorf("isolate clone path escapes managed root: %s", dest)
	}
	return dest, nil
}

// ValidateIsolatedCloneRoot rejects a managed clone root that overlaps either
// the source worktree or its shared Git metadata. The latter is outside the
// linked worktree directory, so checking only the worktree root is insufficient.
func ValidateIsolatedCloneRoot(ctx context.Context, root, sourceRoot string) error {
	base, err := filepath.Abs(root)
	if err != nil {
		return err
	}
	source, err := canonicalRepoRoot(ctx, sourceRoot)
	if err != nil {
		return err
	}
	protected, err := SourceProtectedRoots(ctx, source)
	if err != nil {
		return err
	}
	if strings.HasPrefix(base, `\\`) {
		return fmt.Errorf("isolate clone root must be on a local volume: %s", base)
	}
	for _, path := range protected {
		if pathsOverlap(base, path) {
			return fmt.Errorf("isolate clone root %q overlaps protected source path %q", base, path)
		}
	}
	return nil
}

// RepoRoot resolves the top-level worktree containing path to its canonical
// absolute path.
func RepoRoot(ctx context.Context, path string) (string, error) {
	return canonicalRepoRoot(ctx, path)
}

// SourceProtectedRoots returns the repository worktree root and Git common
// directory. A linked worktree's .git file points at the latter outside the
// worktree, so both locations must be denied to an AppContainer child.
func SourceProtectedRoots(ctx context.Context, sourceRoot string) ([]string, error) {
	root, err := canonicalRepoRoot(ctx, sourceRoot)
	if err != nil {
		return nil, err
	}
	common, err := isolateInspectGit(ctx, root, "rev-parse", "--git-common-dir")
	if err != nil {
		return nil, fmt.Errorf("resolve Git common directory: %w", err)
	}
	common = strings.TrimSpace(common)
	if !filepath.IsAbs(common) {
		common = filepath.Join(root, common)
	}
	common, err = filepath.Abs(common)
	if err != nil {
		return nil, err
	}
	if resolved, resolveErr := filepath.EvalSymlinks(common); resolveErr == nil {
		common = resolved
	}
	if insideOrSame(root, common) {
		return []string{root}, nil
	}
	if insideOrSame(common, root) {
		return []string{common}, nil
	}
	return []string{root, common}, nil
}

// PrepareIsolatedClone creates an independent Git clone outside the source
// repository. The clone has its own object database, no alternates, and no
// origin remote. It intentionally excludes uncommitted source changes, matching
// the prior detached-worktree behavior.
func PrepareIsolatedClone(ctx context.Context, root, sourceRoot, name string) (path string, created bool, err error) {
	if err := validateName(name); err != nil {
		return "", false, err
	}
	source, err := canonicalRepoRoot(ctx, sourceRoot)
	if err != nil {
		return "", false, err
	}
	base, err := filepath.Abs(root)
	if err != nil {
		return "", false, err
	}
	if err := ValidateIsolatedCloneRoot(ctx, base, source); err != nil {
		return "", false, err
	}
	repoDir := filepath.Join(base, isolateRepoKey(source))
	dest := filepath.Join(repoDir, name)
	if !insideDir(repoDir, dest) {
		return "", false, fmt.Errorf("isolate clone path escapes managed root: %s", dest)
	}
	if err := ensurePlainDir(repoDir); err != nil {
		return "", false, err
	}
	markerPath := filepath.Join(repoDir, name+".isolate.json")
	if _, err := os.Lstat(dest); err == nil {
		if err := verifyIsolatedClone(dest, markerPath, source, name); err != nil {
			return "", false, fmt.Errorf("isolate clone already exists but is not a valid managed clone: %w", err)
		}
		remotes, err := isolateInspectGit(ctx, dest, "remote")
		if err != nil {
			return "", false, fmt.Errorf("verify existing isolate clone remotes: %w", err)
		}
		if strings.TrimSpace(remotes) != "" {
			return "", false, fmt.Errorf("existing isolate clone unexpectedly has remotes: %s", strings.TrimSpace(remotes))
		}
		return dest, false, nil
	} else if !errors.Is(err, fs.ErrNotExist) {
		return "", false, err
	}
	if _, err := os.Lstat(markerPath); err == nil {
		return "", false, fmt.Errorf("isolate clone marker already exists without its clone: %s", markerPath)
	} else if !errors.Is(err, fs.ErrNotExist) {
		return "", false, err
	}

	baseCommit, err := isolateInspectGit(ctx, source, "rev-parse", "--verify", "HEAD^{commit}")
	if err != nil {
		return "", false, fmt.Errorf("resolve source HEAD: %w", err)
	}
	baseCommit = strings.TrimSpace(baseCommit)
	if !validCommitID(baseCommit) {
		return "", false, fmt.Errorf("source returned an invalid commit id %q", baseCommit)
	}
	gitExe, err := exec.LookPath("git")
	if err != nil {
		return "", false, fmt.Errorf("find git executable: %w", err)
	}
	gitExe, err = filepath.Abs(gitExe)
	if err != nil {
		return "", false, err
	}
	gitSetup, err := os.MkdirTemp(repoDir, ".git-isolate-setup-")
	if err != nil {
		return "", false, fmt.Errorf("create temporary Git setup: %w", err)
	}
	defer func() {
		if removeErr := os.RemoveAll(gitSetup); removeErr != nil {
			err = errors.Join(err, fmt.Errorf("remove temporary Git setup: %w", removeErr))
		}
	}()
	globalConfig := filepath.Join(gitSetup, "empty.gitconfig")
	if err := os.WriteFile(globalConfig, nil, 0o600); err != nil {
		return "", false, fmt.Errorf("write empty Git config: %w", err)
	}
	templateDir := filepath.Join(gitSetup, "template")
	if err := os.Mkdir(templateDir, 0o700); err != nil {
		return "", false, fmt.Errorf("create empty Git template: %w", err)
	}
	gitEnv := isolatedGitEnv(gitExe, gitSetup, globalConfig, templateDir)
	creating, err := os.MkdirTemp(repoDir, ".c-")
	if err != nil {
		return "", false, fmt.Errorf("create temporary clone directory: %w", err)
	}
	cloneComplete := false
	defer func() {
		if !cloneComplete {
			if removeErr := removePlainTree(creating); removeErr != nil {
				err = errors.Join(err, fmt.Errorf("remove incomplete isolate clone: %w", removeErr))
			}
		}
	}()

	cloneArgs := []string{"clone", "--no-local", "--no-hardlinks", "--no-checkout", "--no-tags", "--no-recurse-submodules", "--template", templateDir, source, creating}
	if _, err := runGitWithEnv(ctx, gitExe, source, gitEnv, cloneArgs...); err != nil {
		return "", false, fmt.Errorf("create independent isolate clone: %w", err)
	}
	if err := verifyCloneGitDir(creating); err != nil {
		return "", false, err
	}
	if _, err := runGitWithEnv(ctx, gitExe, creating, gitEnv, "remote", "remove", "origin"); err != nil {
		return "", false, fmt.Errorf("remove isolate clone origin: %w", err)
	}
	if _, err := runGitWithEnv(ctx, gitExe, creating, gitEnv, "checkout", "--detach", baseCommit); err != nil {
		return "", false, fmt.Errorf("checkout source commit in isolate clone: %w", err)
	}
	if err := verifyCloneGitDir(creating); err != nil {
		return "", false, err
	}
	remotes, err := runGitWithEnv(ctx, gitExe, creating, gitEnv, "remote")
	if err != nil {
		return "", false, fmt.Errorf("verify isolate clone remotes: %w", err)
	}
	if strings.TrimSpace(remotes) != "" {
		return "", false, fmt.Errorf("isolate clone unexpectedly has remotes: %s", strings.TrimSpace(remotes))
	}
	if _, err := os.Lstat(filepath.Join(creating, ".git", "objects", "info", "alternates")); err == nil {
		return "", false, errors.New("isolate clone unexpectedly uses an alternate object store")
	} else if !errors.Is(err, fs.ErrNotExist) {
		return "", false, err
	}
	if err := os.Rename(creating, dest); err != nil {
		return "", false, fmt.Errorf("publish isolate clone: %w", err)
	}
	cloneComplete = true
	marker := isolateCloneMarker{Version: isolateCloneMarkerVersion, Name: name, SourceRoot: source, BaseCommit: baseCommit}
	markerData, err := json.Marshal(marker)
	if err != nil {
		return "", false, err
	}
	markerTemp := markerPath + ".tmp"
	if err := os.WriteFile(markerTemp, markerData, 0o600); err != nil {
		_ = removePlainTree(dest)
		return "", false, fmt.Errorf("write isolate clone marker: %w", err)
	}
	if err := os.Rename(markerTemp, markerPath); err != nil {
		_ = os.Remove(markerTemp)
		_ = removePlainTree(dest)
		return "", false, fmt.Errorf("publish isolate clone marker: %w", err)
	}
	return dest, true, nil
}

// RemoveIsolatedClone removes only a clone created by PrepareIsolatedClone.
// It refuses unknown directories and removes nested symlinks/junctions as links
// without traversing their targets.
func RemoveIsolatedClone(root, sourceRoot, name string) error {
	if err := validateName(name); err != nil {
		return err
	}
	clonePath, err := IsolatedClonePath(root, sourceRoot, name)
	if err != nil {
		return err
	}
	source, err := canonicalRepoRoot(context.Background(), sourceRoot)
	if err != nil {
		return err
	}
	markerPath := filepath.Join(filepath.Dir(clonePath), name+".isolate.json")
	if _, err := os.Lstat(clonePath); errors.Is(err, fs.ErrNotExist) {
		if _, markerErr := os.Lstat(markerPath); errors.Is(markerErr, fs.ErrNotExist) {
			return nil
		} else if markerErr != nil {
			return markerErr
		} else {
			if err := verifyCloneMarker(markerPath, source, name); err != nil {
				return fmt.Errorf("refusing to remove unverified isolate marker: %w", err)
			}
			return os.Remove(markerPath)
		}
	} else if err != nil {
		return err
	}
	if err := verifyIsolatedClone(clonePath, markerPath, source, name); err != nil {
		return fmt.Errorf("refusing to remove unmanaged isolate path: %w", err)
	}
	if err := removePlainTree(clonePath); err != nil {
		return err
	}
	return os.Remove(markerPath)
}

func canonicalRepoRoot(ctx context.Context, sourceRoot string) (string, error) {
	if strings.TrimSpace(sourceRoot) == "" {
		return "", errors.New("isolate clone: empty source repository")
	}
	input, err := absRepoRoot(sourceRoot)
	if err != nil {
		return "", err
	}
	info, err := os.Stat(input)
	if err != nil {
		return "", err
	}
	if !info.IsDir() {
		return "", fmt.Errorf("isolate source is not a directory: %s", input)
	}
	out, err := isolateInspectGit(ctx, input, "rev-parse", "--show-toplevel")
	if err != nil {
		return "", fmt.Errorf("resolve source repository root: %w", err)
	}
	root, err := absRepoRoot(strings.TrimSpace(out))
	if err != nil {
		return "", err
	}
	rootInfo, err := os.Stat(root)
	if err != nil {
		return "", err
	}
	if !rootInfo.IsDir() {
		return "", fmt.Errorf("source repository root is not a directory: %s", root)
	}
	if !insideOrSame(root, input) {
		return "", fmt.Errorf("resolved Git root %q does not contain requested source %q", root, input)
	}
	return root, nil
}

func isolateInspectGit(ctx context.Context, dir string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir = dir
	cmd.Env = isolatedInspectGitEnv()
	var stdout, stderr strings.Builder
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("git %s: %w: %s", strings.Join(args, " "), err, strings.TrimSpace(stdout.String()+"\n"+stderr.String()))
	}
	return stdout.String(), nil
}

func isolatedInspectGitEnv() []string {
	env := make([]string, 0, len(os.Environ())+4)
	for _, entry := range os.Environ() {
		key, _, ok := strings.Cut(entry, "=")
		if !ok || strings.HasPrefix(strings.ToUpper(key), "GIT_") {
			continue
		}
		env = append(env, entry)
	}
	return append(env,
		"GIT_CONFIG_NOSYSTEM=1",
		"GIT_CONFIG_SYSTEM="+os.DevNull,
		"GIT_CONFIG_GLOBAL="+os.DevNull,
		"GIT_ATTR_NOSYSTEM=1",
		"GIT_TERMINAL_PROMPT=0",
	)
}

func isolateRepoKey(sourceRoot string) string {
	key := filepath.Clean(sourceRoot)
	if runtime.GOOS == "windows" {
		key = strings.ToLower(key)
	}
	sum := sha256.Sum256([]byte(key))
	// 64 bits keep the per-repository directory short enough for Windows Git
	// internals. The marker still stores and verifies the full source path, so a
	// theoretical hash collision fails closed instead of reusing another repo.
	return hex.EncodeToString(sum[:8])
}

func pathsOverlap(a, b string) bool {
	a, errA := filepath.Abs(a)
	b, errB := filepath.Abs(b)
	if errA != nil || errB != nil {
		return true
	}
	return insideOrSame(a, b) || insideOrSame(b, a)
}

func insideOrSame(parent, child string) bool {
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

func ensurePlainDir(path string) error {
	abs, err := filepath.Abs(path)
	if err != nil {
		return err
	}
	if strings.HasPrefix(abs, `\\`) {
		return fmt.Errorf("isolate clone root must be on a local volume: %s", abs)
	}
	volume := filepath.VolumeName(abs)
	cur := volume + string(filepath.Separator)
	rel := strings.TrimLeft(strings.TrimPrefix(abs, volume), string(filepath.Separator))
	for _, segment := range strings.Split(rel, string(filepath.Separator)) {
		if segment == "" || segment == "." {
			continue
		}
		cur = filepath.Join(cur, segment)
		info, err := os.Lstat(cur)
		if errors.Is(err, fs.ErrNotExist) {
			if err := os.Mkdir(cur, 0o700); err != nil && !errors.Is(err, fs.ErrExist) {
				return fmt.Errorf("create managed isolate directory %s: %w", cur, err)
			}
			info, err = os.Lstat(cur)
		}
		if err != nil {
			return err
		}
		if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
			return fmt.Errorf("managed isolate path component is not a plain directory: %s", cur)
		}
		real, err := filepath.EvalSymlinks(cur)
		if err != nil || !samePath(real, cur) {
			return fmt.Errorf("managed isolate path component resolves through a link: %s -> %s (%v)", cur, real, err)
		}
	}
	return nil
}

func isolatedGitEnv(gitExe, tempDir, emptyConfig, templateDir string) []string {
	paths := []string{filepath.Dir(gitExe)}
	if runtime.GOOS == "windows" {
		systemRoot := os.Getenv("SystemRoot")
		if systemRoot == "" {
			systemRoot = os.Getenv("SYSTEMROOT")
		}
		if systemRoot != "" {
			paths = append(paths, filepath.Join(systemRoot, "System32"))
		}
		return []string{
			"PATH=" + strings.Join(paths, string(os.PathListSeparator)),
			"SystemRoot=" + systemRoot,
			"WINDIR=" + systemRoot,
			"USERPROFILE=" + tempDir,
			"APPDATA=" + tempDir,
			"LOCALAPPDATA=" + tempDir,
			"TEMP=" + tempDir,
			"TMP=" + tempDir,
			"HOME=" + tempDir,
			"GIT_CONFIG_NOSYSTEM=1",
			"GIT_CONFIG_SYSTEM=" + emptyConfig,
			"GIT_CONFIG_GLOBAL=" + emptyConfig,
			"GIT_ATTR_NOSYSTEM=1",
			"GIT_TEMPLATE_DIR=" + templateDir,
			"GIT_TERMINAL_PROMPT=0",
			"GIT_LFS_SKIP_SMUDGE=1",
		}
	}
	return []string{
		"PATH=" + strings.Join(paths, string(os.PathListSeparator)),
		"HOME=" + tempDir,
		"TMPDIR=" + tempDir,
		"GIT_CONFIG_NOSYSTEM=1",
		"GIT_CONFIG_SYSTEM=" + emptyConfig,
		"GIT_CONFIG_GLOBAL=" + emptyConfig,
		"GIT_ATTR_NOSYSTEM=1",
		"GIT_TEMPLATE_DIR=" + templateDir,
		"GIT_TERMINAL_PROMPT=0",
		"GIT_LFS_SKIP_SMUDGE=1",
	}
}

func runGitWithEnv(ctx context.Context, gitExe, dir string, env []string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, gitExe, args...)
	cmd.Dir = dir
	cmd.Env = env
	var stdout, stderr strings.Builder
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		detail := strings.TrimSpace(stdout.String() + "\n" + stderr.String())
		return "", fmt.Errorf("git %s: %w: %s", strings.Join(args, " "), err, detail)
	}
	return stdout.String(), nil
}

func verifyIsolatedClone(clonePath, markerPath, sourceRoot, name string) error {
	if err := verifyCloneGitDir(clonePath); err != nil {
		return err
	}
	if err := verifyCloneMarker(markerPath, sourceRoot, name); err != nil {
		return err
	}
	if _, err := os.Lstat(filepath.Join(clonePath, ".git", "objects", "info", "alternates")); err == nil {
		return errors.New("clone has an alternate object store")
	} else if !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

func verifyCloneMarker(markerPath, sourceRoot, name string) error {
	data, err := os.ReadFile(markerPath)
	if err != nil {
		return fmt.Errorf("read clone marker: %w", err)
	}
	var marker isolateCloneMarker
	if err := json.Unmarshal(data, &marker); err != nil {
		return fmt.Errorf("parse clone marker: %w", err)
	}
	if marker.Version != isolateCloneMarkerVersion || marker.Name != name || !samePath(marker.SourceRoot, sourceRoot) || !validCommitID(marker.BaseCommit) {
		return errors.New("clone marker does not match the requested source and name")
	}
	return nil
}

func verifyCloneGitDir(clonePath string) error {
	if err := ensurePlainDir(clonePath); err != nil {
		return err
	}
	gitDir := filepath.Join(clonePath, ".git")
	info, err := os.Lstat(gitDir)
	if err != nil {
		return fmt.Errorf("inspect clone .git: %w", err)
	}
	if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return errors.New("isolate clone .git must be an independent plain directory")
	}
	if err := ensurePlainDir(gitDir); err != nil {
		return err
	}
	return nil
}

func removePlainTree(root string) error {
	info, err := os.Lstat(root)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	resolved, resolveErr := filepath.EvalSymlinks(root)
	if info.Mode()&os.ModeSymlink != 0 || (resolveErr == nil && !samePath(root, resolved)) {
		return os.Remove(root)
	}
	if !info.IsDir() {
		return os.Remove(root)
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if err := removePlainTree(filepath.Join(root, entry.Name())); err != nil {
			return err
		}
	}
	return os.Remove(root)
}
