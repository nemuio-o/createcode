package gitops

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"
)

const (
	maxDiffPreviewFiles      = 50
	maxDiffPreviewTotalBytes = 1 << 20
	maxDiffPreviewFileBytes  = 64 << 10
	maxDiffPreviewHunks      = 20
	maxDiffPreviewHunkLines  = 200
)

type DiffPreview struct {
	Available bool              `json:"Available"`
	Reason    string            `json:"Reason,omitempty"`
	Truncated bool              `json:"Truncated"`
	Files     []DiffPreviewFile `json:"Files"`
}

// StageHunkPreview is a bounded, read-only preview of unstaged hunks for one
// tracked file. State binds the preview to the exact repository snapshot that
// a later stage operation must revalidate.
type StageHunkPreview struct {
	Available bool       `json:"Available"`
	Reason    string     `json:"Reason,omitempty"`
	Path      string     `json:"Path"`
	Layer     string     `json:"Layer"`
	State     string     `json:"State"`
	Hunks     []DiffHunk `json:"Hunks"`
}

type DiffPreviewFile struct {
	Path     string     `json:"Path"`
	OrigPath string     `json:"OrigPath,omitempty"`
	Status   string     `json:"Status"`
	Kind     string     `json:"Kind"`
	Hunks    []DiffHunk `json:"Hunks"`
}

type DiffHunk struct {
	Header   string            `json:"Header"`
	OldStart int               `json:"OldStart"`
	OldCount int               `json:"OldCount"`
	NewStart int               `json:"NewStart"`
	NewCount int               `json:"NewCount"`
	Lines    []DiffPreviewLine `json:"Lines"`
}

type DiffPreviewLine struct {
	Kind    string `json:"Kind"`
	Text    string `json:"Text"`
	OldLine *int   `json:"OldLine,omitempty"`
	NewLine *int   `json:"NewLine,omitempty"`
}

var diffHunkHeader = regexp.MustCompile(`^@@ -(\d+)(?:,(\d+))? \+(\d+)(?:,(\d+))? @@`)

// PreviewDiff returns a bounded, read-only unified diff against HEAD for the
// explicitly supplied status paths. It excludes untracked and conflicted files;
// callers still receive those paths with a reason instead of fabricated hunks.
func PreviewDiff(ctx context.Context, dir string, files []FileStatus) (DiffPreview, error) {
	result := DiffPreview{Files: []DiffPreviewFile{}}
	if !IsRepo(ctx, dir) {
		return result, fmt.Errorf("%s is not a git repository", dir)
	}
	if _, err := git(ctx, dir, "rev-parse", "--verify", "HEAD"); err != nil {
		result.Reason = "No committed HEAD; a text diff preview is unavailable."
		return result, nil
	}
	result.Available = true
	ordered := append([]FileStatus(nil), files...)
	sort.Slice(ordered, func(i, j int) bool { return ordered[i].Path < ordered[j].Path })
	if len(ordered) > maxDiffPreviewFiles {
		ordered = ordered[:maxDiffPreviewFiles]
		result.Truncated = true
	}
	remaining := maxDiffPreviewTotalBytes
	for _, status := range ordered {
		if err := ctx.Err(); err != nil {
			return DiffPreview{}, err
		}
		row := DiffPreviewFile{
			Path: status.Path, OrigPath: status.OrigPath,
			Status: string([]byte{status.Index, status.Worktree}), Kind: "text",
			Hunks: []DiffHunk{},
		}
		if !validRepoPath(status.Path) {
			row.Kind = "unsupported-path"
			result.Files = append(result.Files, row)
			continue
		}
		if status.Untracked() {
			row.Kind = "untracked"
			result.Files = append(result.Files, row)
			continue
		}
		if status.Conflicted() {
			row.Kind = "conflicted"
			result.Files = append(result.Files, row)
			continue
		}
		if remaining <= 0 {
			row.Kind = "truncated"
			result.Truncated = true
			result.Files = append(result.Files, row)
			continue
		}
		args := []string{"--literal-pathspecs", "--no-pager", "diff", "--no-ext-diff", "--no-textconv", "--no-color", "--unified=3", "HEAD", "--", filepath.ToSlash(status.Path)}
		out, err := boundedGitOutput(ctx, dir, maxDiffPreviewFileBytes, args...)
		if errors.Is(err, ErrNumstatOutputTooLarge) {
			row.Kind = "truncated"
			result.Truncated = true
			result.Files = append(result.Files, row)
			continue
		}
		if err != nil {
			return DiffPreview{}, err
		}
		if len(out) > remaining {
			row.Kind = "truncated"
			result.Truncated = true
			result.Files = append(result.Files, row)
			continue
		}
		remaining -= len(out)
		if !utf8.Valid(out) || bytes.IndexByte(out, 0) >= 0 || bytes.Contains(out, []byte("Binary files ")) || bytes.Contains(out, []byte("GIT binary patch")) {
			row.Kind = "binary"
			result.Files = append(result.Files, row)
			continue
		}
		parsed, truncated, err := parseDiffPreviewHunks(string(out))
		if err != nil {
			return DiffPreview{}, err
		}
		row.Hunks = parsed
		if truncated {
			row.Kind = "truncated"
			result.Truncated = true
		} else if len(parsed) == 0 {
			row.Kind = "no-text-hunks"
		}
		result.Files = append(result.Files, row)
	}
	return result, nil
}

func parseDiffPreviewHunks(diff string) ([]DiffHunk, bool, error) {
	var hunks []DiffHunk
	var current *DiffHunk
	oldLine, newLine := 0, 0
	truncated := false
	for _, line := range strings.Split(diff, "\n") {
		if match := diffHunkHeader.FindStringSubmatch(strings.TrimSuffix(line, "\r")); match != nil {
			if len(hunks) >= maxDiffPreviewHunks {
				truncated = true
				break
			}
			oldStart, err := strconv.Atoi(match[1])
			if err != nil {
				return nil, false, fmt.Errorf("invalid old hunk line: %w", err)
			}
			oldCount := 1
			if match[2] != "" {
				oldCount, err = strconv.Atoi(match[2])
				if err != nil {
					return nil, false, fmt.Errorf("invalid old hunk count: %w", err)
				}
			}
			newStart, err := strconv.Atoi(match[3])
			if err != nil {
				return nil, false, fmt.Errorf("invalid new hunk line: %w", err)
			}
			newCount := 1
			if match[4] != "" {
				newCount, err = strconv.Atoi(match[4])
				if err != nil {
					return nil, false, fmt.Errorf("invalid new hunk count: %w", err)
				}
			}
			hunks = append(hunks, DiffHunk{Header: line, OldStart: oldStart, OldCount: oldCount, NewStart: newStart, NewCount: newCount, Lines: []DiffPreviewLine{}})
			current = &hunks[len(hunks)-1]
			oldLine, newLine = oldStart, newStart
			continue
		}
		if current == nil || line == "" {
			continue
		}
		line = strings.TrimSuffix(line, "\r")
		if strings.HasPrefix(line, "\\") {
			continue
		}
		if len(line) == 0 {
			continue
		}
		var item DiffPreviewLine
		switch line[0] {
		case ' ':
			old, next := oldLine, newLine
			item = DiffPreviewLine{Kind: "context", Text: line[1:], OldLine: &old, NewLine: &next}
			oldLine++
			newLine++
		case '-':
			old := oldLine
			item = DiffPreviewLine{Kind: "delete", Text: line[1:], OldLine: &old}
			oldLine++
		case '+':
			next := newLine
			item = DiffPreviewLine{Kind: "add", Text: line[1:], NewLine: &next}
			newLine++
		default:
			continue
		}
		if len(current.Lines) >= maxDiffPreviewHunkLines {
			truncated = true
			current = nil
			continue
		}
		current.Lines = append(current.Lines, item)
	}
	return hunks, truncated, nil
}

// PreviewStageHunks returns only index-to-worktree hunks for a tracked file.
// It never exposes staged or HEAD-relative changes as candidates for staging.
func PreviewStageHunks(ctx context.Context, dir, path string, expectedState string) (StageHunkPreview, error) {
	return previewGitHunks(ctx, dir, path, expectedState, "worktree")
}

// PreviewStagedHunks shows the committed-to-index diff for review without
// changing the repository. This lets users verify the result after staging.
func PreviewStagedHunks(ctx context.Context, dir, path string, expectedState string) (StageHunkPreview, error) {
	return previewGitHunks(ctx, dir, path, expectedState, "index")
}

func previewGitHunks(ctx context.Context, dir, path, expectedState, layer string) (StageHunkPreview, error) {
	result := StageHunkPreview{Path: path, Layer: layer, Hunks: []DiffHunk{}}
	if !validRepoPath(path) {
		return result, errors.New("invalid repository path")
	}
	status, err := Status(ctx, dir)
	if err != nil {
		return result, err
	}
	if expectedState == "" || status.State != expectedState {
		return result, ErrStateChanged
	}
	result.State = status.State
	var selected *FileStatus
	for i := range status.Files {
		if status.Files[i].Path == path {
			selected = &status.Files[i]
			break
		}
	}
	if selected == nil {
		result.Reason = "The file has no current changes in this Git layer. Refresh Git status and review again."
		return result, nil
	}
	if selected.Untracked() || selected.Conflicted() {
		result.Reason = "Untracked or conflicted files cannot be staged by hunk. Stage the whole file or resolve the conflict in the Git workspace."
		return result, nil
	}
	statusCode := selected.Worktree
	if layer == "index" {
		statusCode = selected.Index
	}
	if statusCode != 'M' {
		result.Reason = "Hunk review is available only for tracked text modifications; use the whole-file Git controls for additions, deletions, renames, or type changes."
		return result, nil
	}
	diffArgs := []string{"--literal-pathspecs", "--no-pager", "diff"}
	if layer == "index" {
		diffArgs = append(diffArgs, "--cached")
	}
	diffArgs = append(diffArgs, "--no-ext-diff", "--no-textconv", "--no-color", "--unified=3", "--", filepath.ToSlash(path))
	out, err := boundedGitOutput(ctx, dir, maxDiffPreviewFileBytes, diffArgs...)
	if errors.Is(err, ErrNumstatOutputTooLarge) {
		result.Reason = "The diff exceeds the hunk review limit; use the whole-file Git controls instead."
		return result, nil
	}
	if err != nil {
		return result, err
	}
	if !utf8.Valid(out) || bytes.IndexByte(out, 0) >= 0 || bytes.Contains(out, []byte("Binary files ")) || bytes.Contains(out, []byte("GIT binary patch")) {
		result.Reason = "Binary or invalid text changes cannot be reviewed by hunk. Use the whole-file Git controls instead."
		return result, nil
	}
	hunks, truncated, err := parseDiffPreviewHunks(string(out))
	if err != nil {
		return result, err
	}
	if truncated {
		result.Reason = "The diff exceeds the hunk review limit; use the whole-file Git controls instead."
		return result, nil
	}
	if len(hunks) == 0 {
		result.Reason = "No text hunks were found for this file in the selected Git layer."
		return result, nil
	}
	currentState, err := State(ctx, dir)
	if err != nil {
		return result, err
	}
	if currentState != status.State {
		return result, ErrStateChanged
	}
	result.Available = true
	result.Hunks = hunks
	return result, nil
}

// StageHunks applies selected, freshly regenerated unstaged hunks to the Git
// index. The caller must serialize Git mutations and provide the state that was
// shown in the confirmation UI. Git itself verifies each patch against the
// current index before updating it.
func StageHunks(ctx context.Context, dir, path string, selected []int, expectedState string) (string, error) {
	if len(selected) == 0 || len(selected) > maxDiffPreviewHunks {
		return "", errors.New("select between 1 and 20 hunks")
	}
	preview, err := PreviewStageHunks(ctx, dir, path, expectedState)
	if err != nil {
		return "", err
	}
	if !preview.Available {
		return "", errors.New(preview.Reason)
	}
	chosen := make(map[int]bool, len(selected))
	for _, index := range selected {
		if index < 0 || index >= len(preview.Hunks) || chosen[index] {
			return "", errors.New("selected hunk indices are invalid or duplicated")
		}
		chosen[index] = true
	}
	out, err := boundedGitOutput(ctx, dir, maxDiffPreviewFileBytes,
		"--literal-pathspecs", "--no-pager", "diff", "--no-ext-diff", "--no-textconv", "--no-color", "--unified=3", "--", filepath.ToSlash(path))
	if err != nil {
		return "", err
	}
	patch, err := selectedHunkPatch(string(out), chosen)
	if err != nil {
		return "", err
	}
	currentState, err := State(ctx, dir)
	if err != nil {
		return "", err
	}
	if currentState != expectedState {
		return "", ErrStateChanged
	}
	cmd := exec.CommandContext(ctx, "git", "apply", "--cached", "--recount")
	cmd.Dir = dir
	cmd.Stdin = bytes.NewReader(patch)
	_, err = cmd.CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("selected hunks could not be staged; refresh and review the Git workspace")
	}
	return fmt.Sprintf("Staged %d selected hunk(s) from %s.", len(selected), path), nil
}

func selectedHunkPatch(diff string, selected map[int]bool) ([]byte, error) {
	lines := strings.SplitAfter(diff, "\n")
	preamble := make([]string, 0, 8)
	hunks := make([][]string, 0)
	for _, line := range lines {
		if diffHunkHeader.MatchString(strings.TrimSuffix(strings.TrimSuffix(line, "\n"), "\r")) {
			hunks = append(hunks, []string{line})
			continue
		}
		if len(hunks) == 0 {
			preamble = append(preamble, line)
		} else {
			hunks[len(hunks)-1] = append(hunks[len(hunks)-1], line)
		}
	}
	if len(hunks) == 0 || !strings.Contains(strings.Join(preamble, ""), "--- a/") || !strings.Contains(strings.Join(preamble, ""), "+++ b/") {
		return nil, errors.New("the file diff has no applicable text hunks")
	}
	var patch strings.Builder
	for _, line := range preamble {
		patch.WriteString(line)
	}
	count := 0
	for index, hunk := range hunks {
		if selected[index] {
			for _, line := range hunk {
				patch.WriteString(line)
			}
			count++
		}
	}
	if count != len(selected) {
		return nil, errors.New("selected hunk indices no longer match the current diff")
	}
	return []byte(patch.String()), nil
}

// DiffContainsStaged checks both the old committed blob and the staged index
// blob for each staged path. It complements DiffContains, which protects the
// unstaged index-to-worktree side.
func DiffContainsStaged(ctx context.Context, dir string, match func([]byte) bool) (bool, error) {
	if !IsRepo(ctx, dir) {
		return false, fmt.Errorf("%s is not a git repository", dir)
	}
	out, err := git(ctx, dir, "diff", "--cached", "--name-status", "-z", "--no-renames", "--")
	if err != nil {
		return false, err
	}
	parts := strings.Split(strings.TrimSuffix(out, "\x00"), "\x00")
	for i := 0; i+1 < len(parts); i += 2 {
		status, path := parts[i], parts[i+1]
		if !validRepoPath(path) {
			return false, errors.New("invalid changed path")
		}
		if status != "A" {
			base, baseErr := git(ctx, dir, "--no-pager", "show", "HEAD:"+filepath.ToSlash(path))
			if baseErr == nil && match([]byte(base)) {
				return true, nil
			}
			if baseErr != nil {
				if _, headErr := git(ctx, dir, "rev-parse", "--verify", "HEAD"); headErr == nil {
					return false, baseErr
				}
			}
		}
		if status != "D" {
			staged, stagedErr := git(ctx, dir, "--no-pager", "show", ":"+filepath.ToSlash(path))
			if stagedErr != nil {
				return false, stagedErr
			}
			if match([]byte(staged)) {
				return true, nil
			}
		}
	}
	return false, nil
}
