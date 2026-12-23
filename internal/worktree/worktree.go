package worktree

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

type Entry struct {
	Path     string
	Branch   string
	Head     string
	Detached bool
}

type ChangeSummary struct {
	ChangedFiles   int
	StagedFiles    int
	UnstagedFiles  int
	UntrackedFiles int
	ConflictFiles  int
}

var errManagedRootMissing = errors.New("managed worktree dir does not exist")

func git(ctx context.Context, dir string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir = dir
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	if err != nil {
		diagnostics := strings.TrimSpace(strings.TrimSpace(stdout.String()) + "\n" + strings.TrimSpace(stderr.String()))
		return "", fmt.Errorf("git %s: %w: %s", strings.Join(args, " "), err, diagnostics)
	}
	return stdout.String(), nil
}

func IsRepo(ctx context.Context, dir string) bool {
	out, err := git(ctx, dir, "rev-parse", "--is-inside-work-tree")
	return err == nil && strings.TrimSpace(out) == "true"
}

func ResolveRef(ctx context.Context, repoRoot, ref string) (string, error) {
	out, err := git(ctx, repoRoot, "rev-parse", "--verify", ref+"^{commit}")
	if err != nil {
		return "", fmt.Errorf("invalid ref %q: %w", ref, err)
	}
	return strings.TrimSpace(out), nil
}

func absRepoRoot(repoRoot string) (string, error) {
	abs, err := filepath.Abs(repoRoot)
	if err != nil {
		return "", err
	}
	if real, err := filepath.EvalSymlinks(abs); err == nil {
		abs = real
	}
	return abs, nil
}

func managedRoot(repoRoot string, create bool) (string, error) {
	repo, err := absRepoRoot(repoRoot)
	if err != nil {
		return "", err
	}
	cur := repo
	for _, seg := range []string{".createcode", "worktrees"} {
		next := filepath.Join(cur, seg)
		info, err := os.Lstat(next)
		switch {
		case err == nil:
			cur, err = resolveExistingComponent(repo, next, info)
			if err != nil {
				return "", err
			}
		case os.IsNotExist(err):
			if !create {
				return "", fmt.Errorf("%w: %s", errManagedRootMissing, filepath.Join(repo, ".createcode", "worktrees"))
			}
			if err := os.MkdirAll(next, 0o755); err != nil {
				return "", err
			}
			cur = next
		default:
			return "", err
		}
	}
	real, err := filepath.EvalSymlinks(cur)
	if err != nil {
		return "", fmt.Errorf("cannot resolve managed worktree dir %s: %w", cur, err)
	}
	if !insideDir(repo, real) {
		return "", fmt.Errorf("managed worktree dir escapes the repository: %s -> %s", cur, real)
	}
	return real, nil
}

func resolveExistingComponent(repo, path string, info os.FileInfo) (string, error) {
	if info.Mode()&os.ModeSymlink != 0 {
		real, err := filepath.EvalSymlinks(path)
		if err != nil {
			return "", fmt.Errorf("refusing to use %s: cannot resolve symlink: %w", path, err)
		}
		if !insideDir(repo, real) {
			return "", fmt.Errorf("managed worktree dir escapes the repository: %s -> %s", path, real)
		}
		ri, err := os.Stat(real)
		if err != nil || !ri.IsDir() {
			return "", fmt.Errorf("refusing to use %s: not a directory (%s)", path, real)
		}
		return real, nil
	}
	if !info.IsDir() {
		return "", fmt.Errorf("refusing to use %s: not a directory", path)
	}
	return path, nil
}

func validateName(name string) error {
	if strings.TrimSpace(name) == "" {
		return fmt.Errorf("worktree name is empty")
	}
	if strings.ContainsAny(name, `/\: `) {
		return fmt.Errorf("invalid worktree name: %q", name)
	}
	if name == "." || name == ".." || strings.HasPrefix(name, ".") {
		return fmt.Errorf("invalid worktree name: %q", name)
	}
	return nil
}

func insideDir(parent, child string) bool {
	rel, err := filepath.Rel(filepath.Clean(parent), filepath.Clean(child))
	if err != nil || rel == "." || rel == ".." {
		return false
	}
	return !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

func samePath(a, b string) bool {
	a, b = filepath.Clean(a), filepath.Clean(b)
	if runtime.GOOS == "windows" {
		return strings.EqualFold(a, b)
	}
	return a == b
}

func knownWorktree(ctx context.Context, repoRoot, dest string) (bool, error) {
	entries, err := List(ctx, repoRoot)
	if err != nil {
		return false, err
	}
	for _, e := range entries {
		if samePath(e.Path, dest) {
			return true, nil
		}
	}
	return false, nil
}

func Create(ctx context.Context, repoRoot, name string) (string, error) {
	return Assign(ctx, repoRoot, name, "")
}

func Assign(ctx context.Context, repoRoot, name, baseRef string) (string, error) {
	if err := validateName(name); err != nil {
		return "", err
	}
	if !IsRepo(ctx, repoRoot) {
		return "", fmt.Errorf("not a git repository: %s", repoRoot)
	}
	mr, err := managedRoot(repoRoot, true)
	if err != nil {
		return "", err
	}
	dest := filepath.Join(mr, name)
	if !insideDir(mr, dest) {
		return "", fmt.Errorf("refusing to create outside the managed worktree dir: %s", dest)
	}

	if _, err := os.Lstat(dest); err == nil {
		return "", fmt.Errorf("worktree already exists: %s", dest)
	} else if !os.IsNotExist(err) {
		return "", err
	}
	args := []string{"worktree", "add", "-b", "cc/" + name, dest}
	if strings.TrimSpace(baseRef) != "" {
		args = append(args, baseRef)
	}
	if _, err := git(ctx, repoRoot, args...); err != nil {
		return "", err
	}
	return dest, nil
}

func AssignDetached(ctx context.Context, repoRoot, name, baseRef string) (string, error) {
	if err := validateName(name); err != nil {
		return "", err
	}
	if !IsRepo(ctx, repoRoot) {
		return "", fmt.Errorf("not a git repository: %s", repoRoot)
	}
	mr, err := managedRoot(repoRoot, true)
	if err != nil {
		return "", err
	}
	dest := filepath.Join(mr, name)
	if !insideDir(mr, dest) {
		return "", fmt.Errorf("refusing to create outside the managed worktree dir: %s", dest)
	}
	if _, err := os.Lstat(dest); err == nil {
		return "", fmt.Errorf("worktree already exists: %s", dest)
	} else if !os.IsNotExist(err) {
		return "", err
	}
	if strings.TrimSpace(baseRef) == "" {
		baseRef = "HEAD"
	}
	if _, err := git(ctx, repoRoot, "worktree", "add", "--detach", dest, baseRef); err != nil {
		return "", err
	}
	return dest, nil
}

func Path(repoRoot, name string) (string, error) {
	if err := validateName(name); err != nil {
		return "", err
	}
	mr, err := managedRoot(repoRoot, false)
	if err != nil {
		return "", err
	}
	dest := filepath.Join(mr, name)
	if !insideDir(mr, dest) {
		return "", fmt.Errorf("refusing to use a path outside the managed worktree dir: %s", dest)
	}
	return dest, nil
}

func Exists(ctx context.Context, repoRoot, name string) (bool, error) {
	if err := validateName(name); err != nil {
		return false, err
	}
	mr, err := managedRoot(repoRoot, false)
	if err != nil {
		if errors.Is(err, errManagedRootMissing) {
			return false, nil
		}
		return false, err
	}
	dest := filepath.Join(mr, name)
	if _, err := os.Lstat(dest); err != nil {
		if os.IsNotExist(err) {
			return knownWorktree(ctx, repoRoot, dest)
		}
		return false, err
	}
	return true, nil
}

func List(ctx context.Context, repoRoot string) ([]Entry, error) {
	out, err := git(ctx, repoRoot, "worktree", "list", "--porcelain")
	if err != nil {
		return nil, err
	}
	var entries []Entry
	var cur Entry
	flush := func() {
		if cur.Path != "" {
			entries = append(entries, cur)
			cur = Entry{}
		}
	}
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimRight(line, "\r")
		switch {
		case strings.HasPrefix(line, "worktree "):
			cur.Path = strings.TrimPrefix(line, "worktree ")
		case strings.HasPrefix(line, "HEAD "):
			cur.Head = strings.TrimPrefix(line, "HEAD ")
		case strings.HasPrefix(line, "branch "):
			cur.Branch = strings.TrimPrefix(strings.TrimPrefix(line, "branch "), "refs/heads/")
		case line == "detached":
			cur.Detached = true
		case line == "":
			flush()
		}
	}
	flush()
	return entries, nil
}

func SummarizeChanges(ctx context.Context, worktreePath string) (ChangeSummary, error) {
	out, err := git(ctx, worktreePath, "--no-optional-locks", "status", "--porcelain=v1", "-z", "-uall")
	if err != nil {
		return ChangeSummary{}, err
	}
	var summary ChangeSummary
	fields := strings.Split(out, "\x00")
	for i := 0; i < len(fields); i++ {
		entry := fields[i]
		if len(entry) < 4 || entry[2] != ' ' {
			continue
		}
		index, worktree := entry[0], entry[1]
		summary.ChangedFiles++
		if index != ' ' && index != '?' {
			summary.StagedFiles++
		}
		if worktree != ' ' && worktree != '?' {
			summary.UnstagedFiles++
		}
		if index == '?' && worktree == '?' {
			summary.UntrackedFiles++
		}
		switch string([]byte{index, worktree}) {
		case "DD", "AU", "UD", "UA", "DU", "AA", "UU":
			summary.ConflictFiles++
		}
		if index == 'R' || index == 'C' || worktree == 'R' || worktree == 'C' {
			if i+1 < len(fields) {
				i++
			}
		}
	}
	return summary, nil
}

func ChangedFiles(ctx context.Context, wtPath, baseRef string) ([]string, error) {
	seen := map[string]bool{}
	add := func(p string) {
		if p != "" {
			seen[filepath.ToSlash(p)] = true
		}
	}
	if strings.TrimSpace(baseRef) != "" {

		out, err := git(ctx, wtPath, "diff", "--name-only", "-z", "--no-renames", baseRef)
		if err != nil {
			return nil, err
		}
		for _, p := range strings.Split(out, "\x00") {
			add(p)
		}
	}

	out, err := git(ctx, wtPath, "--no-optional-locks", "status", "--porcelain", "-z", "-uall")
	if err != nil {
		return nil, err
	}
	fields := strings.Split(out, "\x00")
	for i := 0; i < len(fields); i++ {
		f := fields[i]
		if len(f) < 4 {
			continue
		}
		xy := f[:2]
		add(f[3:])
		if strings.ContainsAny(xy, "RC") && i+1 < len(fields) {
			i++
			add(fields[i])
		}
	}
	files := make([]string, 0, len(seen))
	for f := range seen {
		files = append(files, f)
	}
	return files, nil
}

func Remove(ctx context.Context, repoRoot, name string, force bool) error {
	if err := validateName(name); err != nil {
		return err
	}
	mr, err := managedRoot(repoRoot, false)
	if err != nil {
		return err
	}
	dest := filepath.Join(mr, name)
	if !insideDir(mr, dest) {
		return fmt.Errorf("refusing to remove outside the managed worktree dir: %s", dest)
	}
	info, err := os.Lstat(dest)
	if err != nil {
		if os.IsNotExist(err) {
			return fmt.Errorf("worktree not found: %s", dest)
		}
		return err
	}

	if !info.IsDir() {
		return fmt.Errorf("refusing to remove %s: not a plain directory (symlink/junction?)", dest)
	}
	real, err := filepath.EvalSymlinks(dest)
	if err != nil {
		return fmt.Errorf("refusing to remove %s: cannot resolve path: %w", dest, err)
	}
	if !samePath(real, dest) {
		return fmt.Errorf("refusing to remove %s: path is a symlink/reparse point (resolves to %s)", dest, real)
	}
	if !insideDir(mr, real) {
		return fmt.Errorf("refusing to remove %s: resolves outside the managed dir (%s)", dest, real)
	}
	known, err := knownWorktree(ctx, repoRoot, dest)
	if err != nil {
		return err
	}
	if !known {
		return fmt.Errorf("refusing to remove %s: not a registered git worktree", dest)
	}
	if !force {
		out, err := git(ctx, dest, "--no-optional-locks", "status", "--porcelain")
		if err != nil {
			return fmt.Errorf("cannot determine worktree status; refusing to remove %s: %w", dest, err)
		}
		if strings.TrimSpace(out) != "" {
			return fmt.Errorf("worktree %s has uncommitted changes; refusing to remove (use force)", dest)
		}
	}
	args := []string{"worktree", "remove", dest}
	if force {
		args = append(args, "--force")
	}
	_, err = git(ctx, repoRoot, args...)
	return err
}
