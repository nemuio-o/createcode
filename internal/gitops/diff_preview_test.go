package gitops

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func runDiffPreviewGit(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v: %s", args, err, output)
	}
}

func TestPreviewDiffCombinesStagedAndUnstagedChangesWithRealLineNumbers(t *testing.T) {
	ctx := context.Background()
	dir := initRepo(t)
	path := filepath.Join(dir, "src", "file with spaces.ts")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("alpha\nold\nomega\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	runDiffPreviewGit(t, dir, "add", "--", "src/file with spaces.ts")
	if _, err := Commit(ctx, dir, "base"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("alpha\nstaged\nomega\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	runDiffPreviewGit(t, dir, "add", "--", "src/file with spaces.ts")
	if err := os.WriteFile(path, []byte("alpha\nstaged\nworking\nomega\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	status, err := Status(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	preview, err := PreviewDiff(ctx, dir, status.Files)
	if err != nil {
		t.Fatalf("PreviewDiff: %v", err)
	}
	if !preview.Available || preview.Truncated || len(preview.Files) != 1 {
		t.Fatalf("preview = %+v", preview)
	}
	file := preview.Files[0]
	if file.Path != "src/file with spaces.ts" || len(file.Hunks) != 1 {
		t.Fatalf("file = %+v", file)
	}
	if !strings.Contains(file.Status, "M") {
		t.Fatalf("status = %q, want staged and/or worktree modification", file.Status)
	}
	var added, deleted, contextLines []string
	for _, hunk := range file.Hunks {
		for _, line := range hunk.Lines {
			switch line.Kind {
			case "add":
				added = append(added, line.Text)
			case "delete":
				deleted = append(deleted, line.Text)
			case "context":
				contextLines = append(contextLines, line.Text)
			}
		}
	}
	if strings.Join(deleted, ",") != "old" || strings.Join(added, ",") != "staged,working" || strings.Join(contextLines, ",") != "alpha,omega" {
		t.Fatalf("diff lines: deleted=%v added=%v context=%v", deleted, added, contextLines)
	}
	for _, hunk := range file.Hunks {
		for _, line := range hunk.Lines {
			if line.Kind == "context" && (line.OldLine == nil || line.NewLine == nil) {
				t.Fatalf("context line numbers missing: %+v", line)
			}
			if line.Kind == "delete" && (line.OldLine == nil || line.NewLine != nil) {
				t.Fatalf("delete line numbers invalid: %+v", line)
			}
			if line.Kind == "add" && (line.NewLine == nil || line.OldLine != nil) {
				t.Fatalf("add line numbers invalid: %+v", line)
			}
		}
	}
}

func TestPreviewDiffMarksNonTextChangesWithoutInventingHunks(t *testing.T) {
	ctx := context.Background()
	dir := initRepo(t)
	if err := os.WriteFile(filepath.Join(dir, "tracked.bin"), []byte{0, 1, 2, 3}, 0o600); err != nil {
		t.Fatal(err)
	}
	runDiffPreviewGit(t, dir, "add", "--", "tracked.bin")
	if _, err := Commit(ctx, dir, "binary"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "tracked.bin"), []byte{0, 1, 2, 4}, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "new.txt"), []byte("untracked content\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	files := []FileStatus{
		{Path: "tracked.bin", Index: ' ', Worktree: 'M'},
		{Path: "new.txt", Index: '?', Worktree: '?'},
		{Path: "conflict.txt", Index: 'U', Worktree: 'U'},
	}
	preview, err := PreviewDiff(ctx, dir, files)
	if err != nil {
		t.Fatalf("PreviewDiff: %v", err)
	}
	if len(preview.Files) != 3 {
		t.Fatalf("files = %+v", preview.Files)
	}
	byPath := map[string]DiffPreviewFile{}
	for _, file := range preview.Files {
		byPath[file.Path] = file
	}
	if byPath["tracked.bin"].Kind != "binary" || len(byPath["tracked.bin"].Hunks) != 0 {
		t.Fatalf("binary file = %+v", byPath["tracked.bin"])
	}
	if byPath["new.txt"].Kind != "untracked" || len(byPath["new.txt"].Hunks) != 0 {
		t.Fatalf("untracked file = %+v", byPath["new.txt"])
	}
	if byPath["conflict.txt"].Kind != "conflicted" || len(byPath["conflict.txt"].Hunks) != 0 {
		t.Fatalf("conflict file = %+v", byPath["conflict.txt"])
	}
}

func TestStageHunksStagesOnlySelectedUnstagedHunkAndRejectsStaleState(t *testing.T) {
	ctx := context.Background()
	dir := initRepo(t)
	path := filepath.Join(dir, "src", "separated.txt")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	base := make([]string, 30)
	for i := range base {
		base[i] = "line-" + strconv.Itoa(i+1)
	}
	if err := os.WriteFile(path, []byte(strings.Join(base, "\n")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	runDiffPreviewGit(t, dir, "add", "--", "src/separated.txt")
	if _, err := Commit(ctx, dir, "base"); err != nil {
		t.Fatal(err)
	}
	working := append([]string(nil), base...)
	working[1] = "first change"
	working[27] = "second change"
	if err := os.WriteFile(path, []byte(strings.Join(working, "\n")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	status, err := Status(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	preview, err := PreviewStageHunks(ctx, dir, "src/separated.txt", status.State)
	if err != nil {
		t.Fatalf("PreviewStageHunks: %v", err)
	}
	if !preview.Available || len(preview.Hunks) != 2 || preview.State != status.State {
		t.Fatalf("preview = %+v, want two state-bound hunks", preview)
	}
	output, err := StageHunks(ctx, dir, "src/separated.txt", []int{0}, preview.State)
	if err != nil {
		t.Fatalf("StageHunks: %v", err)
	}
	if !strings.Contains(output, "1 selected hunk") {
		t.Fatalf("output = %q", output)
	}
	staged, err := git(ctx, dir, "diff", "--cached", "--", "src/separated.txt")
	if err != nil {
		t.Fatal(err)
	}
	unstaged, err := git(ctx, dir, "diff", "--", "src/separated.txt")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(staged, "+first change") || strings.Contains(staged, "+second change") {
		t.Fatalf("staged diff must contain only selected hunk: %s", staged)
	}
	if !strings.Contains(unstaged, "+second change") || strings.Contains(unstaged, "+first change") {
		t.Fatalf("unstaged diff must retain only the other hunk: %s", unstaged)
	}
	stagedStatus, err := Status(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	stagedPreview, err := PreviewStagedHunks(ctx, dir, "src/separated.txt", stagedStatus.State)
	if err != nil {
		t.Fatalf("PreviewStagedHunks: %v", err)
	}
	if !stagedPreview.Available || stagedPreview.Layer != "index" || len(stagedPreview.Hunks) != 1 {
		t.Fatalf("staged preview = %+v, want only the selected Index hunk", stagedPreview)
	}
	var hasSelected, hasUnselected bool
	for _, line := range stagedPreview.Hunks[0].Lines {
		if line.Kind != "add" {
			continue
		}
		hasSelected = hasSelected || line.Text == "first change"
		hasUnselected = hasUnselected || line.Text == "second change"
	}
	if !hasSelected || hasUnselected {
		t.Fatalf("staged preview additions selected=%t unselected=%t: %+v", hasSelected, hasUnselected, stagedPreview.Hunks[0])
	}
	if _, err := StageHunks(ctx, dir, "src/separated.txt", []int{1}, preview.State); !errors.Is(err, ErrStateChanged) {
		t.Fatalf("stale StageHunks error = %v, want ErrStateChanged", err)
	}
}

func TestPreviewStageHunksRefusesWholeFileStatesAndInvalidSelection(t *testing.T) {
	ctx := context.Background()
	dir := initRepo(t)
	tracked := filepath.Join(dir, "tracked.txt")
	if err := os.WriteFile(tracked, []byte("base\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	runDiffPreviewGit(t, dir, "add", "--", "tracked.txt")
	if _, err := Commit(ctx, dir, "base"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(tracked, []byte("changed\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	status, err := Status(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := StageHunks(ctx, dir, "tracked.txt", []int{0, 0}, status.State); err == nil {
		t.Fatal("duplicate hunk selection was accepted")
	}
	if _, err := PreviewStageHunks(ctx, dir, "../outside.txt", status.State); err == nil {
		t.Fatal("traversal path was accepted")
	}
	if err := os.WriteFile(filepath.Join(dir, "untracked.txt"), []byte("new\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	status, err = Status(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	preview, err := PreviewStageHunks(ctx, dir, "untracked.txt", status.State)
	if err != nil {
		t.Fatal(err)
	}
	if preview.Available || !strings.Contains(preview.Reason, "Untracked") {
		t.Fatalf("untracked preview = %+v", preview)
	}
}

func TestPreviewDiffMarksOversizedFileInsteadOfReturningPartialHunks(t *testing.T) {
	ctx := context.Background()
	dir := initRepo(t)
	path := filepath.Join(dir, "large.txt")
	if err := os.WriteFile(path, []byte("base\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	runDiffPreviewGit(t, dir, "add", "--", "large.txt")
	if _, err := Commit(ctx, dir, "base"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(strings.Repeat("x", maxDiffPreviewFileBytes+1)), 0o600); err != nil {
		t.Fatal(err)
	}
	status, err := Status(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	preview, err := PreviewDiff(ctx, dir, status.Files)
	if err != nil {
		t.Fatalf("PreviewDiff: %v", err)
	}
	if !preview.Truncated || len(preview.Files) != 1 || preview.Files[0].Kind != "truncated" || len(preview.Files[0].Hunks) != 0 {
		t.Fatalf("preview = %+v; expected an explicit N/A row without partial data", preview)
	}
}

func TestPreviewDiffUnbornRepositoryAndInvalidPathsStayUnavailable(t *testing.T) {
	ctx := context.Background()
	dir := initRepo(t)
	preview, err := PreviewDiff(ctx, dir, []FileStatus{{Path: "new.txt", Index: 'A', Worktree: ' '}})
	if err != nil || preview.Available || preview.Reason == "" {
		t.Fatalf("unborn preview=%+v err=%v", preview, err)
	}
	committed := filepath.Join(dir, "base.txt")
	if err := os.WriteFile(committed, []byte("base\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	runDiffPreviewGit(t, dir, "add", "--", "base.txt")
	if _, err := Commit(ctx, dir, "base"); err != nil {
		t.Fatal(err)
	}
	preview, err = PreviewDiff(ctx, dir, []FileStatus{{Path: "../outside", Index: ' ', Worktree: 'M'}})
	if err != nil || len(preview.Files) != 1 || preview.Files[0].Kind != "unsupported-path" {
		t.Fatalf("invalid path preview=%+v err=%v", preview, err)
	}
}

func TestDiffContainsStagedChecksIndexContentIncludingUnbornAdditions(t *testing.T) {
	ctx := context.Background()
	dir := initRepo(t)
	marker := []byte("staged private marker")
	if err := os.WriteFile(filepath.Join(dir, "new.txt"), marker, 0o600); err != nil {
		t.Fatal(err)
	}
	runDiffPreviewGit(t, dir, "add", "--", "new.txt")
	found, err := DiffContainsStaged(ctx, dir, func(data []byte) bool { return strings.Contains(string(data), string(marker)) })
	if err != nil || !found {
		t.Fatalf("unborn staged content found=%t err=%v", found, err)
	}
	if _, err := Commit(ctx, dir, "base"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "new.txt"), []byte("replacement\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	runDiffPreviewGit(t, dir, "add", "--", "new.txt")
	found, err = DiffContainsStaged(ctx, dir, func(data []byte) bool { return strings.Contains(string(data), "replacement") })
	if err != nil || !found {
		t.Fatalf("staged replacement found=%t err=%v", found, err)
	}
	found, err = DiffContainsStaged(ctx, dir, func(data []byte) bool { return strings.Contains(string(data), "absent marker") })
	if err != nil || found {
		t.Fatalf("unexpected staged match found=%t err=%v", found, err)
	}
}
