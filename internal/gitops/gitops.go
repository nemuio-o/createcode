// Package gitops runs small git operations for the workspace.
package gitops

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

const (
	maxNumstatOutputBytes = 8 << 20
	maxFileHistoryBytes   = 4 << 20
	maxLineStatItems      = 100
	maxBranchSummaryItems = 100
)

var ErrNumstatOutputTooLarge = errors.New("git numstat output exceeds the configured limit")
var ErrFileHistoryOutputTooLarge = errors.New("git file history exceeds the configured limit")

// ErrNotRepository identifies a workspace that is not inside a Git repository.
var ErrNotRepository = errors.New("not a git repository")

// Result reports the outcome of Commit.
type Result struct {
	Committed bool
	Hash      string
	Subject   string
}

// FileStatus is one entry from `git status --porcelain`. Index and Worktree
// hold the staged and unstaged status characters (e.g. 'M', 'A', '?'), so a
// caller can tell what is staged from what is only modified on disk.
type FileStatus struct {
	Path     string
	OrigPath string
	Index    byte
	Worktree byte
}

// Staged reports whether the entry has staged changes.
func (f FileStatus) Staged() bool {
	return f.Index != ' ' && f.Index != '?'
}

// Untracked reports whether the entry is an untracked file.
func (f FileStatus) Untracked() bool {
	return f.Index == '?' && f.Worktree == '?'
}

// Conflicted reports an unresolved merge conflict from porcelain status.
func (f FileStatus) Conflicted() bool {
	return f.Index == 'U' || f.Worktree == 'U' || f.Index == 'A' && f.Worktree == 'A' || f.Index == 'D' && f.Worktree == 'D'
}

// Status summarizes the working tree and its relation to the upstream branch.
// Upstream is empty when the branch has no tracking branch, in which case Ahead
// and Behind are zero.
type RepoStatus struct {
	State              string `json:"state"`
	Branch             string
	Upstream           string
	Ahead              int
	Behind             int
	Files              []FileStatus
	LineStatsAvailable bool           `json:"LineStatsAvailable,omitempty"`
	LineStats          []FileLineStat `json:"LineStats,omitempty"`
	LineStatsTruncated bool           `json:"LineStatsTruncated,omitempty"`
	DiffPreview        *DiffPreview   `json:"DiffPreview,omitempty"`
}

// FileLineStat summarizes added and deleted lines without returning diff text.
// Added and Deleted are nil when Git cannot count the file (binary, untracked,
// conflicted, or unavailable content).
type FileLineStat struct {
	Path    string `json:"Path"`
	Added   *int   `json:"Added"`
	Deleted *int   `json:"Deleted"`
	Kind    string `json:"Kind"`
}

type numstatEntry struct {
	added   int
	deleted int
	binary  bool
}

func git(ctx context.Context, dir string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	s := string(out)
	if err != nil {
		return s, fmt.Errorf("git %s: %w: %s", strings.Join(args, " "), err, strings.TrimSpace(s))
	}
	return s, nil
}

// IsRepo reports whether dir is inside a git work tree.
func IsRepo(ctx context.Context, dir string) bool {
	out, err := git(ctx, dir, "rev-parse", "--is-inside-work-tree")
	return err == nil && strings.TrimSpace(out) == "true"
}

func WorktreeRoot(ctx context.Context, dir string) (string, error) {
	out, err := git(ctx, dir, "rev-parse", "--show-toplevel")
	if err != nil {
		return "", err
	}
	return filepath.EvalSymlinks(strings.TrimSpace(out))
}

// Commit stages all changes under dir (git add -A .) and commits them, so a
// subdirectory only commits its own tree. A clean tree returns Committed=false
// with no error.
func Commit(ctx context.Context, dir, message string) (Result, error) {
	message = strings.TrimSpace(message)
	if message == "" {
		return Result{}, fmt.Errorf("empty commit message")
	}
	if !IsRepo(ctx, dir) {
		return Result{}, fmt.Errorf("%s is not a git repository", dir)
	}
	if _, err := git(ctx, dir, "add", "-A", "."); err != nil {
		return Result{}, err
	}
	out, err := git(ctx, dir, "commit", "-m", message)
	if err != nil {
		if isNothingToCommit(out) {
			return Result{Committed: false}, nil
		}
		return Result{}, err
	}
	res := Result{Committed: true, Subject: firstLine(message)}
	if hash, herr := git(ctx, dir, "rev-parse", "--short", "HEAD"); herr == nil {
		res.Hash = strings.TrimSpace(hash)
	}
	return res, nil
}

// Branches lists local branch names (sorted by git).
func Branches(ctx context.Context, dir string) ([]string, error) {
	if !IsRepo(ctx, dir) {
		return nil, fmt.Errorf("%w: %s", ErrNotRepository, dir)
	}
	out, err := git(ctx, dir, "branch", "--format=%(refname:short)")
	if err != nil {
		return nil, err
	}
	var names []string
	for _, line := range strings.Split(out, "\n") {
		if n := strings.TrimSpace(line); n != "" {
			names = append(names, n)
		}
	}
	return names, nil
}

// BranchSummary is a read-only snapshot of one local branch tip and its
// configured upstream relation. Ahead and Behind are nil when the branch has
// no usable upstream; zero is only returned after Git successfully compares
// both refs.
type BranchSummary struct {
	Name         string `json:"name"`
	Commit       string `json:"commit"`
	LastCommitAt string `json:"lastCommitAt"`
	Subject      string `json:"subject"`
	Upstream     string `json:"upstream"`
	Ahead        *int   `json:"ahead"`
	Behind       *int   `json:"behind"`
}

// BranchSummaries returns local branch tips sorted from oldest to newest,
// bounded to at most maxBranchSummaryItems. It never fetches or changes refs.
func BranchSummaries(ctx context.Context, dir string, limit int) ([]BranchSummary, bool, error) {
	if !IsRepo(ctx, dir) {
		return nil, false, fmt.Errorf("%s is not a git repository", dir)
	}
	if limit <= 0 || limit > maxBranchSummaryItems {
		limit = maxBranchSummaryItems
	}
	format := "%(refname:short)%00%(refname)%00%(objectname)%00%(committerdate:iso-strict)%00%(subject)%00%(upstream:short)%00%(upstream)"
	out, err := git(ctx, dir, "for-each-ref", "--sort=committerdate", "--count="+strconv.Itoa(limit+1), "--format="+format, "refs/heads")
	if err != nil {
		return nil, false, err
	}
	lines := strings.Split(strings.TrimRight(out, "\r\n"), "\n")
	if len(lines) == 1 && lines[0] == "" {
		return []BranchSummary{}, false, nil
	}
	truncated := len(lines) > limit
	if truncated {
		lines = lines[:limit]
	}
	items := make([]BranchSummary, 0, len(lines))
	for _, line := range lines {
		fields := strings.Split(line, "\x00")
		if len(fields) != 7 || strings.TrimSpace(fields[0]) == "" || strings.TrimSpace(fields[1]) == "" || strings.TrimSpace(fields[2]) == "" || strings.TrimSpace(fields[3]) == "" {
			return nil, false, fmt.Errorf("parse git branch summary: malformed for-each-ref record")
		}
		item := BranchSummary{
			Name: strings.TrimSpace(fields[0]), Commit: strings.TrimSpace(fields[2]),
			LastCommitAt: strings.TrimSpace(fields[3]), Subject: fields[4], Upstream: strings.TrimSpace(fields[5]),
		}
		upstreamRef, branchRef := strings.TrimSpace(fields[6]), strings.TrimSpace(fields[1])
		if upstreamRef != "" {
			if strings.HasPrefix(upstreamRef, "refs/") && strings.HasPrefix(branchRef, "refs/heads/") {
				counts, countErr := git(ctx, dir, "rev-list", "--left-right", "--count", upstreamRef+"..."+branchRef)
				if countErr == nil {
					parts := strings.Fields(counts)
					if len(parts) == 2 {
						behind, behindErr := strconv.Atoi(parts[0])
						ahead, aheadErr := strconv.Atoi(parts[1])
						if behindErr == nil && aheadErr == nil && behind >= 0 && ahead >= 0 {
							item.Ahead, item.Behind = &ahead, &behind
						}
					}
				}
			}
		}
		items = append(items, item)
	}
	return items, truncated, nil
}

// ValidBranchName checks a branch name with `git check-ref-format`.
func ValidBranchName(ctx context.Context, dir, name string) error {
	if strings.TrimSpace(name) == "" {
		return fmt.Errorf("empty branch name")
	}
	if _, err := git(ctx, dir, "check-ref-format", "--branch", name); err != nil {
		return fmt.Errorf("invalid branch name %q: %w", name, err)
	}
	return nil
}

// CreateBranch creates branch name at HEAD. With checkout it also switches to
// it (`git switch -c`), which works on an unborn branch; without checkout it
// uses `git branch`, which requires an existing commit.
func CreateBranch(ctx context.Context, dir, name string, checkout bool) error {
	if !IsRepo(ctx, dir) {
		return fmt.Errorf("%s is not a git repository", dir)
	}
	if err := ValidBranchName(ctx, dir, name); err != nil {
		return err
	}
	if checkout {
		_, err := git(ctx, dir, "switch", "-c", name)
		return err
	}
	_, err := git(ctx, dir, "branch", name)
	return err
}

// SwitchBranch checks out an existing branch.
func SwitchBranch(ctx context.Context, dir, name string) error {
	if !IsRepo(ctx, dir) {
		return fmt.Errorf("%s is not a git repository", dir)
	}
	if err := ValidBranchName(ctx, dir, name); err != nil {
		return err
	}
	_, err := git(ctx, dir, "switch", name)
	return err
}

// CurrentBranch returns the current branch name. It works on an unborn branch
// (a repository with no commits yet) and returns "HEAD" when detached.
func CurrentBranch(ctx context.Context, dir string) (string, error) {
	if !IsRepo(ctx, dir) {
		return "", fmt.Errorf("%s is not a git repository", dir)
	}
	if out, err := git(ctx, dir, "branch", "--show-current"); err == nil {
		if b := strings.TrimSpace(out); b != "" {
			return b, nil
		}
	}
	out, err := git(ctx, dir, "rev-parse", "--abbrev-ref", "HEAD")
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(out), nil
}

// Status reports the current branch, its upstream tracking relation, and the
// working-tree file states (staged, unstaged, and untracked).
func Status(ctx context.Context, dir string) (RepoStatus, error) {
	if !IsRepo(ctx, dir) {
		return RepoStatus{}, fmt.Errorf("%w: %s", ErrNotRepository, dir)
	}
	st := RepoStatus{}
	branch, err := CurrentBranch(ctx, dir)
	if err != nil {
		return RepoStatus{}, err
	}
	st.Branch = branch
	// Upstream is optional: a branch without one is not an error.
	if up, err := git(ctx, dir, "rev-parse", "--abbrev-ref", "--symbolic-full-name", "@{upstream}"); err == nil {
		st.Upstream = strings.TrimSpace(up)
		if out, err := git(ctx, dir, "rev-list", "--left-right", "--count", "@{upstream}...HEAD"); err == nil {
			if f := strings.Fields(out); len(f) == 2 {
				st.Behind, _ = strconv.Atoi(f[0])
				st.Ahead, _ = strconv.Atoi(f[1])
			}
		}
	}
	out, err := git(ctx, dir, "status", "--porcelain", "-z", "-uall")
	if err != nil {
		return RepoStatus{}, err
	}
	st.Files = parsePorcelain(out)
	st.State, err = State(ctx, dir)
	if err != nil {
		return RepoStatus{}, err
	}
	return st, nil
}

// LineStats returns bounded per-path added/deleted line counts relative to
// HEAD. Staged and unstaged changes are measured together so edits to the same
// file are not double-counted. Diff bodies are never read by this function.
func LineStats(ctx context.Context, dir string, files []FileStatus) ([]FileLineStat, bool, error) {
	if !IsRepo(ctx, dir) {
		return nil, false, fmt.Errorf("%s is not a git repository", dir)
	}

	counts := make(map[string]numstatEntry)
	if _, err := git(ctx, dir, "rev-parse", "--verify", "HEAD"); err == nil {
		args := []string{"--no-pager", "diff", "--numstat", "-z", "--find-renames=50%", "-l1000", "--no-ext-diff", "--no-textconv", "HEAD"}
		out, err := boundedGitOutput(ctx, dir, maxNumstatOutputBytes, args...)
		if err != nil {
			return nil, false, err
		}
		entries, err := parseNumstatZ(out)
		if err != nil {
			return nil, false, err
		}
		for path, entry := range entries {
			counts[path] = entry
		}
	}

	rows := make([]FileLineStat, 0, len(files)+len(counts))
	included := make(map[string]bool, len(files)+len(counts))
	for _, file := range files {
		path := file.Path
		if path == "" {
			continue
		}
		if file.Untracked() {
			rows = append(rows, FileLineStat{Path: path, Kind: "untracked"})
			included[path] = true
			continue
		}
		if file.Conflicted() {
			rows = append(rows, FileLineStat{Path: path, Kind: "unavailable"})
			included[path] = true
			continue
		}
		if entry, ok := counts[path]; ok {
			rows = append(rows, lineStatRow(path, entry))
		} else {
			rows = append(rows, FileLineStat{Path: path, Kind: "unavailable"})
		}
		included[path] = true
	}
	// Keep a numstat path if Git changed the working tree between the status and
	// diff snapshots. Such a race must not silently discard an observed change.
	for path, entry := range counts {
		if !included[path] {
			rows = append(rows, lineStatRow(path, entry))
		}
	}

	sort.Slice(rows, func(i, j int) bool {
		aKnown := rows[i].Added != nil && rows[i].Deleted != nil
		bKnown := rows[j].Added != nil && rows[j].Deleted != nil
		if aKnown != bKnown {
			return aKnown
		}
		if aKnown {
			a := int64(*rows[i].Added) + int64(*rows[i].Deleted)
			b := int64(*rows[j].Added) + int64(*rows[j].Deleted)
			if a != b {
				return a > b
			}
		}
		return rows[i].Path < rows[j].Path
	})
	truncated := len(rows) > maxLineStatItems
	if truncated {
		rows = rows[:maxLineStatItems]
	}
	return rows, truncated, nil
}

func lineStatRow(path string, entry numstatEntry) FileLineStat {
	if entry.binary {
		return FileLineStat{Path: path, Kind: "binary"}
	}
	added, deleted := entry.added, entry.deleted
	return FileLineStat{Path: path, Added: &added, Deleted: &deleted, Kind: "text"}
}

func boundedGitOutput(ctx context.Context, dir string, limit int, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir = dir
	cmd.Stderr = io.Discard
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	out, readErr := io.ReadAll(io.LimitReader(stdout, int64(limit)+1))
	if readErr != nil {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		return nil, readErr
	}
	if len(out) > limit {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		return nil, ErrNumstatOutputTooLarge
	}
	if err := cmd.Wait(); err != nil {
		return nil, fmt.Errorf("git %s failed: %w", strings.Join(args, " "), err)
	}
	return out, nil
}

func parseNumstatZ(out []byte) (map[string]numstatEntry, error) {
	entries := make(map[string]numstatEntry)
	for len(out) > 0 {
		end := bytes.IndexByte(out, 0)
		if end < 0 {
			return nil, errors.New("malformed git numstat output")
		}
		header := out[:end]
		out = out[end+1:]
		firstTab := bytes.IndexByte(header, '\t')
		if firstTab < 0 {
			return nil, errors.New("malformed git numstat record")
		}
		rest := header[firstTab+1:]
		secondRelative := bytes.IndexByte(rest, '\t')
		if secondRelative < 0 {
			return nil, errors.New("malformed git numstat record")
		}
		secondTab := firstTab + 1 + secondRelative
		addedRaw, deletedRaw, pathRaw := header[:firstTab], header[firstTab+1:secondTab], header[secondTab+1:]
		if len(pathRaw) == 0 {
			oldEnd := bytes.IndexByte(out, 0)
			if oldEnd < 0 {
				return nil, errors.New("malformed git rename numstat record")
			}
			out = out[oldEnd+1:]
			newEnd := bytes.IndexByte(out, 0)
			if newEnd < 0 || newEnd == 0 {
				return nil, errors.New("malformed git rename numstat record")
			}
			pathRaw = out[:newEnd]
			out = out[newEnd+1:]
		}
		path := string(pathRaw)
		if path == "" {
			return nil, errors.New("empty path in git numstat record")
		}
		if bytes.Equal(addedRaw, []byte("-")) && bytes.Equal(deletedRaw, []byte("-")) {
			entries[path] = numstatEntry{binary: true}
			continue
		}
		added, err := strconv.Atoi(string(addedRaw))
		if err != nil || added < 0 {
			return nil, fmt.Errorf("invalid added-line count for %q", path)
		}
		deleted, err := strconv.Atoi(string(deletedRaw))
		if err != nil || deleted < 0 {
			return nil, fmt.Errorf("invalid deleted-line count for %q", path)
		}
		entries[path] = numstatEntry{added: added, deleted: deleted}
	}
	return entries, nil
}

func State(ctx context.Context, dir string) (string, error) {
	hash := sha256.New()
	for _, args := range [][]string{{"rev-parse", "--verify", "HEAD"}, {"symbolic-ref", "-q", "HEAD"}, {"for-each-ref", "--format=%(refname)%00%(objectname)"}, {"status", "--porcelain=v1", "-z", "-uall"}, {"--no-pager", "diff", "--no-ext-diff", "--binary"}, {"--no-pager", "diff", "--cached", "--no-ext-diff", "--binary"}} {
		out, err := git(ctx, dir, args...)
		if err != nil && args[0] != "rev-parse" && args[0] != "symbolic-ref" {
			return "", err
		}
		_, _ = io.WriteString(hash, out)
		_, _ = hash.Write([]byte{0})
	}
	untracked, err := git(ctx, dir, "ls-files", "--others", "--exclude-standard", "-z")
	if err != nil {
		return "", err
	}
	for _, path := range strings.Split(untracked, "\x00") {
		if path == "" {
			continue
		}
		full := filepath.Join(dir, filepath.FromSlash(path))
		info, err := os.Lstat(full)
		if err != nil {
			return "", err
		}
		_, _ = io.WriteString(hash, path)
		if info.Mode()&os.ModeSymlink != 0 {
			link, err := os.Readlink(full)
			if err != nil {
				return "", err
			}
			_, _ = io.WriteString(hash, link)
			continue
		}
		if !info.Mode().IsRegular() {
			continue
		}
		file, err := os.Open(full)
		if err != nil {
			return "", err
		}
		_, err = io.Copy(hash, file)
		file.Close()
		if err != nil {
			return "", err
		}
	}
	return hex.EncodeToString(hash.Sum(nil)), nil
}

type HistoryItem struct {
	Hash        string   `json:"hash"`
	Subject     string   `json:"subject"`
	Author      string   `json:"author"`
	Date        string   `json:"date"`
	Parents     []string `json:"parents"`
	Decorations string   `json:"decorations"`
}

// FileHistoryItem is a read-only commit touching one selected repository path.
// Git rename detection is heuristic; binary and merge changes may not have
// line counts, so missing counts are represented as unknown rather than zero.
type FileHistoryItem struct {
	Hash    string `json:"hash"`
	Subject string `json:"subject"`
	Author  string `json:"author"`
	Date    string `json:"date"`
	Kind    string `json:"kind"`
	Added   *int   `json:"added,omitempty"`
	Deleted *int   `json:"deleted,omitempty"`
}

type FileHistoryPage struct {
	Path      string            `json:"path"`
	Items     []FileHistoryItem `json:"items"`
	Truncated bool              `json:"truncated"`
}

// FileHistory returns commits reachable from the selected worktree's HEAD that
// touch path, following Git's rename heuristic. It never fetches remote refs.
func FileHistory(ctx context.Context, dir, path string, limit int) (FileHistoryPage, error) {
	if !validRepoPath(path) {
		return FileHistoryPage{}, errors.New("invalid repository path")
	}
	if limit < 1 || limit > 100 {
		return FileHistoryPage{}, errors.New("invalid file history limit")
	}
	repoPath := filepath.ToSlash(filepath.Clean(filepath.FromSlash(path)))
	args := []string{
		"--no-pager", "--literal-pathspecs", "log", "--follow", "--no-ext-diff", "--no-textconv", "--numstat",
		"--format=%H%x00%s%x00%an%x00%aI",
		"-n", strconv.Itoa(limit + 1), "--", repoPath,
	}
	out, err := boundedGitOutput(ctx, dir, maxFileHistoryBytes, args...)
	if err != nil {
		if errors.Is(err, ErrNumstatOutputTooLarge) {
			return FileHistoryPage{}, ErrFileHistoryOutputTooLarge
		}
		return FileHistoryPage{}, err
	}
	items, err := parseFileHistoryOutput(out)
	if err != nil {
		return FileHistoryPage{}, err
	}
	truncated := len(items) > limit
	if truncated {
		items = items[:limit]
	}
	return FileHistoryPage{Items: items, Truncated: truncated}, nil
}

func parseFileHistoryOutput(out []byte) ([]FileHistoryItem, error) {
	items := make([]FileHistoryItem, 0)
	var current *FileHistoryItem
	for _, line := range strings.Split(string(out), "\n") {
		line = strings.TrimSuffix(line, "\r")
		if line == "" {
			continue
		}
		fields := strings.SplitN(line, "\x00", 4)
		if len(fields) == 4 && validCommitObjectHash(fields[0]) {
			if _, err := time.Parse(time.RFC3339Nano, fields[3]); err != nil {
				return nil, errors.New("malformed git file history date")
			}
			items = append(items, FileHistoryItem{
				Hash: fields[0], Subject: fields[1], Author: fields[2],
				Date: fields[3], Kind: "unknown",
			})
			current = &items[len(items)-1]
			continue
		}
		if current == nil {
			return nil, errors.New("malformed git file history output")
		}
		stat := strings.SplitN(line, "\t", 3)
		if len(stat) != 3 || stat[2] == "" {
			return nil, errors.New("malformed git file history numstat")
		}
		if stat[0] == "-" && stat[1] == "-" {
			current.Kind = "binary"
			current.Added = nil
			current.Deleted = nil
			continue
		}
		added, addErr := strconv.Atoi(stat[0])
		deleted, delErr := strconv.Atoi(stat[1])
		if addErr != nil || delErr != nil || added < 0 || deleted < 0 {
			return nil, errors.New("invalid git file history line counts")
		}
		if current.Kind == "binary" {
			continue
		}
		if current.Kind != "text" {
			current.Added = new(int)
			current.Deleted = new(int)
		}
		*current.Added += added
		*current.Deleted += deleted
		current.Kind = "text"
	}
	return items, nil
}

func validCommitObjectHash(hash string) bool {
	if len(hash) != 40 && len(hash) != 64 {
		return false
	}
	for _, char := range hash {
		if !(char >= '0' && char <= '9') && !(char >= 'a' && char <= 'f') && !(char >= 'A' && char <= 'F') {
			return false
		}
	}
	return true
}

func History(ctx context.Context, dir string, offset, limit int) ([]HistoryItem, error) {
	return history(ctx, dir, false, offset, limit)
}

// BranchHistory returns ancestry reachable from local and remote-tracking
// branches. It does not fetch or inspect tags, so the result reflects only
// refs already present in this repository.
func BranchHistory(ctx context.Context, dir string, offset, limit int) ([]HistoryItem, error) {
	return history(ctx, dir, true, offset, limit)
}

func history(ctx context.Context, dir string, branches bool, offset, limit int) ([]HistoryItem, error) {
	if !IsRepo(ctx, dir) {
		return nil, fmt.Errorf("%w: %s", ErrNotRepository, dir)
	}
	args := []string{"--no-pager", "log"}
	if branches {
		args = append(args, "--branches", "--remotes")
	}
	args = append(args, "--topo-order", "--decorate=short", "--format=%H%x00%s%x00%an%x00%aI%x00%P%x00%D", "--skip="+strconv.Itoa(offset), "-n", strconv.Itoa(limit))
	out, err := git(ctx, dir, args...)
	if err != nil {
		if _, headErr := git(ctx, dir, "rev-parse", "--verify", "HEAD"); headErr != nil && IsRepo(ctx, dir) {
			return []HistoryItem{}, nil
		}
		return nil, err
	}
	items := []HistoryItem{}
	for _, line := range strings.Split(strings.TrimSpace(out), "\n") {
		fields := strings.Split(line, "\x00")
		if len(fields) == 6 {
			parents := []string{}
			if strings.TrimSpace(fields[4]) != "" {
				parents = strings.Fields(fields[4])
			}
			items = append(items, HistoryItem{
				Hash: fields[0], Subject: fields[1], Author: fields[2], Date: fields[3],
				Parents: parents, Decorations: strings.TrimSpace(fields[5]),
			})
		}
	}
	return items, nil
}

func resolveRevision(ctx context.Context, dir, revision string) (string, error) {
	if revision == "" || strings.HasPrefix(revision, "-") || strings.ContainsAny(revision, "\r\n\x00") {
		return "", errors.New("invalid revision")
	}
	out, err := git(ctx, dir, "rev-parse", "--verify", "--end-of-options", revision+"^{commit}")
	return strings.TrimSpace(out), err
}

func validRepoPath(path string) bool {
	clean := filepath.Clean(filepath.FromSlash(path))
	return path != "" && !filepath.IsAbs(clean) && clean != "." && clean != ".." && !strings.HasPrefix(clean, ".."+string(filepath.Separator)) && !strings.ContainsAny(path, "\x00\r\n") && !strings.HasPrefix(path, ":")
}

func Show(ctx context.Context, dir, revision, path string) (map[string]string, error) {
	hash, err := resolveRevision(ctx, dir, revision)
	if err != nil {
		return nil, err
	}
	if path != "" {
		if !validRepoPath(path) {
			return nil, errors.New("invalid repository path")
		}
		content, err := git(ctx, dir, "--no-pager", "show", hash+":"+filepath.ToSlash(filepath.Clean(path)))
		return map[string]string{"revision": hash, "content": content}, err
	}
	diff, err := git(ctx, dir, "--no-pager", "show", "--no-ext-diff", "--no-color", "--format=fuller", hash, "--")
	return map[string]string{"revision": hash, "diff": diff}, err
}

type Action struct {
	Action        string   `json:"action"`
	Paths         []string `json:"paths,omitempty"`
	Message       string   `json:"message,omitempty"`
	Branch        string   `json:"branch,omitempty"`
	Revision      string   `json:"revision,omitempty"`
	All           bool     `json:"all,omitempty"`
	ExpectedState string   `json:"expectedState"`
	Confirmed     bool     `json:"confirmed"`
}

var ErrStateChanged = errors.New("repository state changed; review the current state")
var ErrConfirmationRequired = errors.New("review impact and confirm using the current repository state")

func Apply(ctx context.Context, dir string, action Action) (string, error) {
	status, err := Status(ctx, dir)
	if err != nil {
		return "", err
	}
	if action.ExpectedState == "" || status.State != action.ExpectedState {
		return "", ErrStateChanged
	}
	if (action.Action == "push" || action.Action == "restore" || action.Action == "stash" || action.Action == "switch" && len(status.Files) > 0) && !action.Confirmed {
		return "", ErrConfirmationRequired
	}
	for _, path := range action.Paths {
		if !validRepoPath(path) {
			return "", errors.New("invalid repository path")
		}
	}
	switch action.Action {
	case "fetch":
		return git(ctx, dir, "fetch", "--")
	case "pull":
		if len(status.Files) > 0 {
			return "", errors.New("commit or explicitly stash changes before pulling")
		}
		return git(ctx, dir, "pull", "--ff-only", "--")
	case "push":
		return git(ctx, dir, "push", "--")
	case "switch":
		if err := ValidBranchName(ctx, dir, action.Branch); err != nil {
			return "", err
		}
		return git(ctx, dir, "switch", "--", action.Branch)
	case "stage":
		if action.All {
			return git(ctx, dir, "add", "-A", "--", ".")
		}
		if len(action.Paths) == 0 {
			return "", errors.New("paths required")
		}
		return git(ctx, dir, append([]string{"--literal-pathspecs", "add", "--"}, action.Paths...)...)
	case "commit":
		if strings.TrimSpace(action.Message) == "" {
			return "", errors.New("commit message required")
		}
		if action.All {
			if _, err := git(ctx, dir, "add", "-A", "--", "."); err != nil {
				return "", err
			}
		}
		return git(ctx, dir, "commit", "-m", action.Message, "--")
	case "restore":
		if len(action.Paths) == 0 {
			return "", errors.New("paths required")
		}
		revision, err := resolveRevision(ctx, dir, action.Revision)
		if err != nil {
			return "", err
		}
		return git(ctx, dir, append([]string{"--literal-pathspecs", "restore", "--source=" + revision, "--worktree", "--"}, action.Paths...)...)
	case "stash":
		return git(ctx, dir, "stash", "push", "--include-untracked", "-m", "CreateCode explicit stash", "--")
	default:
		return "", errors.New("unsupported git action")
	}
}

// parsePorcelain parses NUL-separated `git status --porcelain -z` output. A
// rename/copy entry is emitted as "XY <new>\0<old>\0", so the following field
// is the original path.
func parsePorcelain(out string) []FileStatus {
	fields := strings.Split(out, "\x00")
	var files []FileStatus
	for i := 0; i < len(fields); i++ {
		f := fields[i]
		if len(f) < 4 || f[2] != ' ' {
			continue
		}
		fs := FileStatus{Index: f[0], Worktree: f[1], Path: f[3:]}
		if fs.Index == 'R' || fs.Index == 'C' || fs.Worktree == 'R' || fs.Worktree == 'C' {
			if i+1 < len(fields) {
				i++
				fs.OrigPath = fields[i]
			}
		}
		files = append(files, fs)
	}
	return files
}

// Diff returns the unified diff of the working tree. With staged=true it diffs
// the index against HEAD (`git diff --cached`), otherwise the working tree
// against the index.
func Diff(ctx context.Context, dir string, staged bool) (string, error) {
	if !IsRepo(ctx, dir) {
		return "", fmt.Errorf("%s is not a git repository", dir)
	}
	args := []string{"--no-pager", "diff", "--no-color"}
	if staged {
		args = append(args, "--cached")
	}
	return git(ctx, dir, args...)
}

func DiffContains(ctx context.Context, dir, revision string, match func([]byte) bool) (bool, error) {
	if !IsRepo(ctx, dir) {
		return false, fmt.Errorf("%s is not a git repository", dir)
	}
	type changedBlob struct {
		status string
		path   string
		base   string
	}
	var changes []changedBlob
	var target string
	parseChanges := func(out, base string) {
		parts := strings.Split(strings.TrimSuffix(out, "\x00"), "\x00")
		if out == "" {
			return
		}
		for i := 0; i+1 < len(parts); i += 2 {
			changes = append(changes, changedBlob{status: parts[i], path: parts[i+1], base: base})
		}
	}
	if revision == "" {
		out, err := git(ctx, dir, "diff", "--name-status", "-z", "--no-renames", "--")
		if err != nil {
			return false, err
		}
		parseChanges(out, "")
	} else {
		hash, err := resolveRevision(ctx, dir, revision)
		if err != nil {
			return false, err
		}
		target = hash
		parents, err := git(ctx, dir, "rev-list", "--parents", "-n", "1", hash)
		if err != nil {
			return false, err
		}
		fields := strings.Fields(parents)
		if len(fields) == 0 {
			return false, fmt.Errorf("revision has no commit identity")
		}
		if len(fields) == 1 {
			out, err := git(ctx, dir, "diff-tree", "--root", "--no-commit-id", "--name-status", "-r", "-z", "--no-renames", hash)
			if err != nil {
				return false, err
			}
			parseChanges(out, "")
		} else {
			for _, base := range fields[1:] {
				out, err := git(ctx, dir, "diff", "--name-status", "-z", "--no-renames", base, hash, "--")
				if err != nil {
					return false, err
				}
				parseChanges(out, base)
			}
		}
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return false, err
	}
	defer root.Close()
	for _, change := range changes {
		status, path := change.status, filepath.FromSlash(change.path)
		if !validRepoPath(path) {
			return false, fmt.Errorf("invalid changed path")
		}
		if status != "A" && (revision == "" || change.base != "") {
			ref := ":" + filepath.ToSlash(path)
			if revision != "" {
				ref = change.base + ":" + filepath.ToSlash(path)
			}
			content, err := git(ctx, dir, "--no-pager", "show", ref)
			if err != nil {
				return false, err
			}
			if match([]byte(content)) {
				return true, nil
			}
		}
		if status != "D" {
			var content []byte
			if revision == "" {
				content, err = root.ReadFile(path)
			} else {
				ref := target + ":" + filepath.ToSlash(path)
				var text string
				text, err = git(ctx, dir, "--no-pager", "show", ref)
				content = []byte(text)
			}
			if err != nil {
				return false, err
			}
			if match(content) {
				return true, nil
			}
		}
	}
	return false, nil
}

func isNothingToCommit(out string) bool {
	l := strings.ToLower(out)
	return strings.Contains(l, "nothing to commit") ||
		strings.Contains(l, "nothing added to commit") ||
		strings.Contains(l, "no changes added to commit")
}

func firstLine(s string) string {
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = s[:i]
	}
	return strings.TrimSpace(s)
}
