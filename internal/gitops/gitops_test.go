package gitops

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func initRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	run := func(args ...string) {
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v: %s", args, err, out)
		}
	}
	run("init", "-q")
	run("config", "user.email", "t@e")
	run("config", "user.name", "t")
	return dir
}

func TestReviewedActionsPreserveChangesAndPastView(t *testing.T) {
	ctx := context.Background()
	dir := initRepo(t)
	file := filepath.Join(dir, "file.txt")
	if err := os.WriteFile(file, []byte("first\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := Commit(ctx, dir, "first"); err != nil {
		t.Fatal(err)
	}
	history, err := History(ctx, dir, 0, 30)
	if err != nil || len(history) != 1 {
		t.Fatalf("history %v %v", history, err)
	}
	first := history[0].Hash
	if err := CreateBranch(ctx, dir, "other", false); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte("local unsaved\n"), 0600); err != nil {
		t.Fatal(err)
	}
	status, err := Status(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Apply(ctx, dir, Action{Action: "switch", Branch: "other", ExpectedState: status.State}); !errors.Is(err, ErrConfirmationRequired) {
		t.Fatalf("dirty switch %v", err)
	}
	if _, err := Apply(ctx, dir, Action{Action: "restore", Revision: first, Paths: []string{"file.txt"}, ExpectedState: status.State}); !errors.Is(err, ErrConfirmationRequired) {
		t.Fatalf("restore without confirmation %v", err)
	}
	view, err := Show(ctx, dir, first, "file.txt")
	if err != nil || view["content"] != "first\n" {
		t.Fatalf("past view %v %v", view, err)
	}
	actual, _ := os.ReadFile(file)
	if string(actual) != "local unsaved\n" {
		t.Fatal("past view changed worktree")
	}
	if err := os.WriteFile(file, []byte("newer local\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := Apply(ctx, dir, Action{Action: "restore", Revision: first, Paths: []string{"file.txt"}, ExpectedState: status.State, Confirmed: true}); !errors.Is(err, ErrStateChanged) {
		t.Fatalf("stale state overwrite %v", err)
	}
	status, err = Status(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Apply(ctx, dir, Action{Action: "switch", Branch: "other", ExpectedState: status.State, Confirmed: true}); err != nil {
		t.Fatalf("safe confirmed switch %v", err)
	}
	actual, _ = os.ReadFile(file)
	if string(actual) != "newer local\n" {
		t.Fatal("switch discarded edits")
	}
	status, err = Status(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Apply(ctx, dir, Action{Action: "restore", Revision: first, Paths: []string{"file.txt"}, ExpectedState: status.State, Confirmed: true}); err != nil {
		t.Fatal(err)
	}
	actual, _ = os.ReadFile(file)
	if strings.ReplaceAll(string(actual), "\r\n", "\n") != "first\n" {
		t.Fatalf("confirmed restore not applied: %q", actual)
	}
}

func TestUntrackedContentChangesReviewedState(t *testing.T) {
	dir := initRepo(t)
	path := filepath.Join(dir, "new.txt")
	ctx := context.Background()
	if err := os.WriteFile(path, []byte("one"), 0600); err != nil {
		t.Fatal(err)
	}
	first, err := State(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("two"), 0600); err != nil {
		t.Fatal(err)
	}
	second, err := State(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	if first == second {
		t.Fatal("untracked content absent from state")
	}
}

func TestRemoteActionsAgainstLocalBare(t *testing.T) {
	ctx := context.Background()
	dir := initRepo(t)
	remote := filepath.Join(t.TempDir(), "remote.git")
	if out, err := exec.Command("git", "init", "--bare", remote).CombinedOutput(); err != nil {
		t.Fatalf("bare %v %s", err, out)
	}
	if _, err := git(ctx, dir, "remote", "add", "origin", remote); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "a"), []byte("one"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := Commit(ctx, dir, "first"); err != nil {
		t.Fatal(err)
	}
	branch, err := CurrentBranch(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = git(ctx, dir, "push", "-u", "origin", branch); err != nil {
		t.Fatal(err)
	}
	for _, action := range []string{"fetch", "pull", "push"} {
		state, err := State(ctx, dir)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = Apply(ctx, dir, Action{Action: action, ExpectedState: state, Confirmed: true}); err != nil {
			t.Fatalf("%s %v", action, err)
		}
	}
}

func TestRejectedPullAndPushPreserveLocalCommitAndFiles(t *testing.T) {
	ctx := context.Background()
	dir := initRepo(t)
	remote := filepath.Join(t.TempDir(), "remote.git")
	if out, err := exec.Command("git", "init", "--bare", remote).CombinedOutput(); err != nil {
		t.Fatalf("bare %v %s", err, out)
	}
	if _, err := git(ctx, dir, "remote", "add", "origin", remote); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dir, "tracked.txt")
	if err := os.WriteFile(file, []byte("base\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := Commit(ctx, dir, "base"); err != nil {
		t.Fatal(err)
	}
	branch, err := CurrentBranch(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := git(ctx, dir, "push", "-u", "origin", branch); err != nil {
		t.Fatal(err)
	}
	remoteWork := filepath.Join(t.TempDir(), "remote-work")
	if out, err := exec.Command("git", "clone", remote, remoteWork).CombinedOutput(); err != nil {
		t.Fatalf("clone %v %s", err, out)
	}
	for _, args := range [][]string{{"config", "user.name", "remote-test"}, {"config", "user.email", "remote@example.invalid"}} {
		cmd := exec.Command("git", args...)
		cmd.Dir = remoteWork
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("configure remote clone: %v %s", err, out)
		}
	}
	if err := os.WriteFile(filepath.Join(remoteWork, "tracked.txt"), []byte("remote\n"), 0600); err != nil {
		t.Fatal(err)
	}
	remoteCommit := exec.Command("git", "-C", remoteWork, "commit", "-am", "remote")
	if out, err := remoteCommit.CombinedOutput(); err != nil {
		t.Fatalf("remote commit: %v %s", err, out)
	}
	if out, err := exec.Command("git", "-C", remoteWork, "push", "origin", branch).CombinedOutput(); err != nil {
		t.Fatalf("remote push: %v %s", err, out)
	}
	if err := os.WriteFile(file, []byte("local\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := Commit(ctx, dir, "local"); err != nil {
		t.Fatal(err)
	}
	before, err := git(ctx, dir, "rev-parse", "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	state, err := State(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Apply(ctx, dir, Action{Action: "pull", ExpectedState: state}); err == nil {
		t.Fatal("divergent pull unexpectedly succeeded")
	}
	state, err = State(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Apply(ctx, dir, Action{Action: "push", ExpectedState: state, Confirmed: true}); err == nil {
		t.Fatal("non-fast-forward push unexpectedly succeeded")
	}
	after, err := git(ctx, dir, "rev-parse", "HEAD")
	if err != nil || after != before {
		t.Fatalf("failed remote actions changed HEAD: before=%q after=%q err=%v", before, after, err)
	}
	data, err := os.ReadFile(file)
	if err != nil || string(data) != "local\n" {
		t.Fatalf("failed remote actions changed local file: %q err=%v", data, err)
	}
}

func TestIsRepo(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not found in PATH")
	}
	dir := initRepo(t)
	if !IsRepo(context.Background(), dir) {
		t.Fatalf("IsRepo(%q) = false, want true", dir)
	}
	if IsRepo(context.Background(), t.TempDir()) {
		t.Fatalf("IsRepo(non-repo) = true, want false")
	}
}

func TestCommit(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not found in PATH")
	}
	ctx := context.Background()
	dir := initRepo(t)
	if err := os.WriteFile(dir+"/a.txt", []byte("hello\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	res, err := Commit(ctx, dir, "first")
	if err != nil {
		t.Fatalf("Commit: %v", err)
	}
	if !res.Committed {
		t.Fatalf("Committed = false, want true")
	}
	if res.Hash == "" {
		t.Fatalf("Hash = empty, want short hash")
	}
	if res.Subject != "first" {
		t.Fatalf("Subject = %q, want %q", res.Subject, "first")
	}
	cmd := exec.Command("git", "rev-parse", "--short", "HEAD")
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("rev-parse: %v: %s", err, out)
	}
	if strings.TrimSpace(string(out)) != res.Hash {
		t.Fatalf("HEAD short hash = %q, want %q", strings.TrimSpace(string(out)), res.Hash)
	}
	logCmd := exec.Command("git", "log", "--oneline")
	logCmd.Dir = dir
	logOut, err := logCmd.CombinedOutput()
	if err != nil {
		t.Fatalf("log: %v: %s", err, logOut)
	}
	if !strings.Contains(string(logOut), "first") {
		t.Fatalf("git log = %q, want substring %q", logOut, "first")
	}
}

func TestCommitNothingToCommit(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not found in PATH")
	}
	dir := initRepo(t)
	res, err := Commit(context.Background(), dir, "x")
	if err != nil {
		t.Fatalf("Commit: %v", err)
	}
	if res.Committed {
		t.Fatalf("Committed = true, want false")
	}
}

func TestCommitEmptyMessage(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not found in PATH")
	}
	dir := initRepo(t)
	if _, err := Commit(context.Background(), dir, "  "); err == nil {
		t.Fatalf("Commit with empty message: err = nil, want error")
	}
}

func TestCommitNotARepo(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not found in PATH")
	}
	if _, err := Commit(context.Background(), t.TempDir(), "x"); err == nil {
		t.Fatalf("Commit in non-repo: err = nil, want error")
	}
}

func TestCurrentBranch(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not found in PATH")
	}
	dir := initRepo(t)
	b, err := CurrentBranch(context.Background(), dir)
	if err != nil {
		t.Fatalf("CurrentBranch: %v", err)
	}
	if strings.TrimSpace(b) == "" || b == "HEAD" {
		t.Fatalf("CurrentBranch = %q, want a named branch", b)
	}
	if _, err := CurrentBranch(context.Background(), t.TempDir()); err == nil {
		t.Fatalf("CurrentBranch in non-repo: err = nil, want error")
	}
}

func TestStatus(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not found in PATH")
	}
	ctx := context.Background()
	dir := initRepo(t)
	st, err := Status(ctx, dir)
	if err != nil {
		t.Fatalf("Status: %v", err)
	}
	if st.Branch == "" || len(st.Files) != 0 {
		t.Fatalf("clean Status = %+v, want branch set and no files", st)
	}

	if err := os.WriteFile(filepath.Join(dir, "new.txt"), []byte("x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	st, err = Status(ctx, dir)
	if err != nil {
		t.Fatalf("Status: %v", err)
	}
	if len(st.Files) != 1 {
		t.Fatalf("Files = %+v, want 1 untracked entry", st.Files)
	}
	f := st.Files[0]
	if f.Path != "new.txt" || !f.Untracked() || f.Staged() {
		t.Fatalf("file = %+v, want untracked new.txt", f)
	}

	if _, err := Commit(ctx, dir, "add new"); err != nil {
		t.Fatalf("Commit: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "new.txt"), []byte("y\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	st, err = Status(ctx, dir)
	if err != nil {
		t.Fatalf("Status: %v", err)
	}
	if len(st.Files) != 1 || st.Files[0].Worktree != 'M' || st.Files[0].Staged() {
		t.Fatalf("Files = %+v, want a single unstaged modification", st.Files)
	}

	if _, err := Status(ctx, t.TempDir()); err == nil {
		t.Fatalf("Status in non-repo: err = nil, want error")
	}
}

func TestStatusRename(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not found in PATH")
	}
	ctx := context.Background()
	dir := initRepo(t)
	if err := os.WriteFile(filepath.Join(dir, "old.txt"), []byte("hello world\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Commit(ctx, dir, "add old"); err != nil {
		t.Fatalf("Commit: %v", err)
	}
	run := func(args ...string) {
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v: %s", args, err, out)
		}
	}
	run("mv", "old.txt", "renamed.txt")
	st, err := Status(ctx, dir)
	if err != nil {
		t.Fatalf("Status: %v", err)
	}
	if len(st.Files) != 1 {
		t.Fatalf("Files = %+v, want 1 rename entry", st.Files)
	}
	if f := st.Files[0]; f.Path != "renamed.txt" || f.OrigPath != "old.txt" || !f.Staged() {
		t.Fatalf("rename entry = %+v, want staged renamed.txt <- old.txt", f)
	}
}

func TestLineStatsSummarizeStagedUnstagedBinaryUntrackedAndRename(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not found in PATH")
	}
	ctx := context.Background()
	dir := initRepo(t)
	run := func(args ...string) {
		t.Helper()
		cmd := exec.CommandContext(ctx, "git", args...)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v: %s", args, err, out)
		}
	}
	write := func(path string, data []byte) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, path), data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("edited.txt", []byte("one\ntwo\nthree\n"))
	write("binary.dat", []byte{0, 1, 2})
	write("old-name.txt", []byte("same\ncontent\n"))
	run("add", ".")
	run("commit", "-m", "base")

	// One staged edit and a second unstaged edit to the same file must add
	// their per-layer line counts without returning either diff body.
	write("edited.txt", []byte("one\nfour\n"))
	run("add", "edited.txt")
	write("edited.txt", []byte("one\nfour\nfive\nsix\n"))
	write("binary.dat", []byte{0, 1, 2, 3})
	write("untracked.txt", []byte("many\nlines\nremain\n"))
	run("mv", "old-name.txt", "renamed.txt")

	status, err := Status(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	rows, truncated, err := LineStats(ctx, dir, status.Files)
	if err != nil {
		t.Fatalf("LineStats: %v", err)
	}
	if truncated {
		t.Fatal("unexpected truncation")
	}
	byPath := make(map[string]FileLineStat, len(rows))
	for _, row := range rows {
		byPath[row.Path] = row
	}
	if row := byPath["edited.txt"]; row.Added == nil || *row.Added != 3 || row.Deleted == nil || *row.Deleted != 2 || row.Kind != "text" {
		t.Fatalf("edited.txt stats = %+v, want +3/-2 text", row)
	}
	if row := byPath["binary.dat"]; row.Kind != "binary" || row.Added != nil || row.Deleted != nil {
		t.Fatalf("binary.dat stats = %+v, want N/A binary", row)
	}
	if row := byPath["untracked.txt"]; row.Kind != "untracked" || row.Added != nil || row.Deleted != nil {
		t.Fatalf("untracked stats = %+v, want N/A untracked", row)
	}
	if row, ok := byPath["renamed.txt"]; !ok || row.Kind != "text" || row.Added == nil || *row.Added != 0 || row.Deleted == nil || *row.Deleted != 0 {
		t.Fatalf("rename stats = %+v, present=%v; want renamed path and zero changed lines", row, ok)
	}
	if _, ok := byPath["old-name.txt"]; ok {
		t.Fatal("100% rename should be reported under the new path only")
	}
	conflicted, _, err := LineStats(ctx, dir, []FileStatus{{Path: "edited.txt", Index: 'U'}})
	if err != nil {
		t.Fatal(err)
	}
	var conflictedRow *FileLineStat
	for i := range conflicted {
		if conflicted[i].Path == "edited.txt" {
			conflictedRow = &conflicted[i]
			break
		}
	}
	if conflictedRow == nil || conflictedRow.Kind != "unavailable" || conflictedRow.Added != nil || conflictedRow.Deleted != nil {
		t.Fatalf("conflicted stats=%+v, want edited.txt N/A", conflicted)
	}
}

func TestLineStatsAreBoundedAndReturnTopHundred(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not found in PATH")
	}
	ctx := context.Background()
	dir := initRepo(t)
	files := make([]FileStatus, 101)
	for i := range files {
		path := fmt.Sprintf("untracked-%03d.txt", i)
		if err := os.WriteFile(filepath.Join(dir, path), []byte("lines\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		files[i] = FileStatus{Path: path, Index: '?', Worktree: '?'}
	}
	rows, truncated, err := LineStats(ctx, dir, files)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != maxLineStatItems || !truncated {
		t.Fatalf("rows=%d truncated=%v; want %d true", len(rows), truncated, maxLineStatItems)
	}
	if rows[0].Path != "untracked-000.txt" || rows[len(rows)-1].Path != "untracked-099.txt" {
		t.Fatalf("bounded rows are not deterministically sorted: first=%q last=%q", rows[0].Path, rows[len(rows)-1].Path)
	}
	if _, err := boundedGitOutput(ctx, dir, 1, "status", "--porcelain=v1"); !errors.Is(err, ErrNumstatOutputTooLarge) {
		t.Fatalf("boundedGitOutput error=%v, want output limit error", err)
	}
}

func TestParsePorcelain(t *testing.T) {
	in := " M a.txt\x00?? b.txt\x00R  new.txt\x00old.txt\x00"
	got := parsePorcelain(in)
	if len(got) != 3 {
		t.Fatalf("parsePorcelain = %+v, want 3 entries", got)
	}
	if got[0].Path != "a.txt" || got[0].Index != ' ' || got[0].Worktree != 'M' {
		t.Fatalf("entry0 = %+v", got[0])
	}
	if !got[1].Untracked() || got[1].Path != "b.txt" {
		t.Fatalf("entry1 = %+v", got[1])
	}
	if got[2].Path != "new.txt" || got[2].OrigPath != "old.txt" || !got[2].Staged() {
		t.Fatalf("entry2 = %+v", got[2])
	}
}

func TestDiff(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not found in PATH")
	}
	ctx := context.Background()
	dir := initRepo(t)
	if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte("old\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Commit(ctx, dir, "add a"); err != nil {
		t.Fatalf("Commit: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte("new\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	unstaged, err := Diff(ctx, dir, false)
	if err != nil {
		t.Fatalf("Diff: %v", err)
	}
	if !strings.Contains(unstaged, "-old") || !strings.Contains(unstaged, "+new") {
		t.Fatalf("Diff = %q, want the a.txt change", unstaged)
	}
	stagedEmpty, err := Diff(ctx, dir, true)
	if err != nil {
		t.Fatalf("Diff staged: %v", err)
	}
	if strings.TrimSpace(stagedEmpty) != "" {
		t.Fatalf("staged Diff = %q, want empty before staging", stagedEmpty)
	}
	run := exec.Command("git", "add", "a.txt")
	run.Dir = dir
	if out, err := run.CombinedOutput(); err != nil {
		t.Fatalf("git add: %v: %s", err, out)
	}
	staged, err := Diff(ctx, dir, true)
	if err != nil {
		t.Fatalf("Diff staged: %v", err)
	}
	if !strings.Contains(staged, "+new") {
		t.Fatalf("staged Diff = %q, want the staged change", staged)
	}
	if _, err := Diff(ctx, t.TempDir(), false); err == nil {
		t.Fatalf("Diff in non-repo: err = nil, want error")
	}
}

func TestBranchOps(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not found in PATH")
	}
	ctx := context.Background()
	dir := initRepo(t)
	if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte("a\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Commit(ctx, dir, "init"); err != nil {
		t.Fatalf("Commit: %v", err)
	}

	names, err := Branches(ctx, dir)
	if err != nil || len(names) != 1 {
		t.Fatalf("Branches = %v, err = %v", names, err)
	}
	if err := CreateBranch(ctx, dir, "feature", false); err != nil {
		t.Fatalf("CreateBranch: %v", err)
	}
	if names, _ = Branches(ctx, dir); len(names) != 2 {
		t.Fatalf("after create = %v, want 2", names)
	}
	if err := SwitchBranch(ctx, dir, "feature"); err != nil {
		t.Fatalf("SwitchBranch: %v", err)
	}
	if cur, _ := CurrentBranch(ctx, dir); cur != "feature" {
		t.Fatalf("current = %q, want feature", cur)
	}
	if err := CreateBranch(ctx, dir, "a..b", false); err == nil {
		t.Fatalf("invalid name: err = nil, want error")
	}
	if err := SwitchBranch(ctx, dir, "nope"); err == nil {
		t.Fatalf("switch missing: err = nil, want error")
	}

	// On an unborn branch, create+checkout via `switch -c` still works.
	dir2 := initRepo(t)
	if err := CreateBranch(ctx, dir2, "first", true); err != nil {
		t.Fatalf("CreateBranch checkout on unborn: %v", err)
	}
	if cur, _ := CurrentBranch(ctx, dir2); cur != "first" {
		t.Fatalf("current = %q, want first", cur)
	}
}

// Committing from a subdirectory must not stage files outside it.
func TestCommitConfinesToDir(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not found in PATH")
	}
	ctx := context.Background()
	repo := initRepo(t)
	if err := os.WriteFile(filepath.Join(repo, "root.txt"), []byte("r\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	sub := filepath.Join(repo, "sub")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sub, "inner.txt"), []byte("i\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	res, err := Commit(ctx, sub, "sub only")
	if err != nil {
		t.Fatalf("Commit: %v", err)
	}
	if !res.Committed {
		t.Fatalf("Committed = false, want true")
	}
	cmd := exec.Command("git", "status", "--porcelain")
	cmd.Dir = repo
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("status: %v: %s", err, out)
	}
	if !strings.Contains(string(out), "root.txt") {
		t.Fatalf("status = %q, want root.txt still untracked", out)
	}
	if strings.Contains(string(out), "inner.txt") {
		t.Fatalf("status = %q, inner.txt should be committed", out)
	}
}

func TestHistoryRecordsAncestryAndMergeDecorations(t *testing.T) {
	ctx := context.Background()
	dir := initRepo(t)
	run := func(args ...string) string {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v: %s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	if err := os.WriteFile(filepath.Join(dir, "base.txt"), []byte("base\\n"), 0600); err != nil {
		t.Fatal(err)
	}
	run("add", "base.txt")
	run("commit", "-q", "-m", "base")
	baseSHA := run("rev-parse", "HEAD")
	mainBranch := run("branch", "--show-current")
	run("checkout", "-q", "-b", "feature")
	if err := os.WriteFile(filepath.Join(dir, "feature.txt"), []byte("feature\\n"), 0600); err != nil {
		t.Fatal(err)
	}
	run("add", "feature.txt")
	run("commit", "-q", "-m", "feature")
	featureSHA := run("rev-parse", "HEAD")
	run("checkout", "-q", mainBranch)
	if err := os.WriteFile(filepath.Join(dir, "main.txt"), []byte("main\\n"), 0600); err != nil {
		t.Fatal(err)
	}
	run("add", "main.txt")
	run("commit", "-q", "-m", "main")
	mainSHA := run("rev-parse", "HEAD")
	run("merge", "--no-ff", "-q", "-m", "merge feature", "feature")
	mergeSHA := run("rev-parse", "HEAD")

	items, err := History(ctx, dir, 0, 30)
	if err != nil || len(items) != 4 {
		t.Fatalf("history got %d items, err %v: %+v", len(items), err, items)
	}
	if items[0].Hash != mergeSHA || len(items[0].Parents) != 2 ||
		items[0].Parents[0] != mainSHA || items[0].Parents[1] != featureSHA {
		t.Fatalf("actual merge parent order not retained: %+v", items[0])
	}
	if !strings.Contains(items[0].Decorations, "HEAD -> "+mainBranch) {
		t.Fatalf("HEAD branch ref decoration absent: %+v", items[0])
	}
	bySHA := make(map[string]HistoryItem)
	for _, item := range items {
		bySHA[item.Hash] = item
	}
	if len(bySHA[baseSHA].Parents) != 0 {
		t.Fatalf("root commit should have zero parents: %+v", bySHA[baseSHA])
	}
	if len(bySHA[mainSHA].Parents) != 1 || bySHA[mainSHA].Parents[0] != baseSHA ||
		len(bySHA[featureSHA].Parents) != 1 || bySHA[featureSHA].Parents[0] != baseSHA {
		t.Fatalf("each divergent branch must link to base: %+v", bySHA)
	}
}

func TestBranchHistoryIncludesDivergedLocalHeadsWithoutChangingCurrentHistory(t *testing.T) {
	ctx := context.Background()
	dir := initRepo(t)
	run := func(args ...string) string {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v: %s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	commit := func(name, file string) string {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, file), []byte(name+"\n"), 0600); err != nil {
			t.Fatal(err)
		}
		run("add", file)
		run("commit", "-q", "-m", name)
		return run("rev-parse", "HEAD")
	}
	base := commit("base", "base.txt")
	mainBranch := run("branch", "--show-current")
	run("checkout", "-q", "-b", "feature/side")
	feature := commit("feature tip", "feature.txt")
	run("checkout", "-q", mainBranch)
	main := commit("main tip", "main.txt")

	current, err := History(ctx, dir, 0, 30)
	if err != nil || len(current) != 2 || current[0].Hash != main {
		t.Fatalf("current HEAD history = %+v, %v; want only main tip and base", current, err)
	}
	items, err := BranchHistory(ctx, dir, 0, 30)
	if err != nil || len(items) != 3 {
		t.Fatalf("branch history = %+v, %v; want both diverged tips and their base", items, err)
	}
	byHash := make(map[string]HistoryItem)
	for _, item := range items {
		byHash[item.Hash] = item
	}
	if len(byHash[main].Parents) != 1 || byHash[main].Parents[0] != base ||
		len(byHash[feature].Parents) != 1 || byHash[feature].Parents[0] != base {
		t.Fatalf("divergent heads must both point to the common base: %+v", byHash)
	}
	if !strings.Contains(byHash[feature].Decorations, "feature/side") || !strings.Contains(byHash[main].Decorations, "HEAD -> "+mainBranch) {
		t.Fatalf("branch-tip decorations missing: %+v", byHash)
	}
}

func TestFileHistoryFollowsRenameAndReportsKnownTextCounts(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not available")
	}
	ctx := context.Background()
	dir := initRepo(t)
	run := func(args ...string) string {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v: %s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	write := func(path string, content []byte) {
		t.Helper()
		full := filepath.Join(dir, filepath.FromSlash(path))
		if err := os.MkdirAll(filepath.Dir(full), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, content, 0600); err != nil {
			t.Fatal(err)
		}
	}
	commit := func(subject string) string {
		t.Helper()
		run("add", "-A")
		run("commit", "-q", "-m", subject)
		return run("rev-parse", "HEAD")
	}
	write("src/old.ts", []byte("const a = 1;\nconst b = 2;\n"))
	firstHash := commit("Add source")
	write("src/old.ts", []byte("const a = 1;\nconst b = 3;\nconst c = 4;\n"))
	editHash := commit("Update source")
	if err := os.Rename(filepath.Join(dir, "src", "old.ts"), filepath.Join(dir, "src", "main.ts")); err != nil {
		t.Fatal(err)
	}
	renameHash := commit("Rename source")

	page, err := FileHistory(ctx, dir, "src/main.ts", 10)
	if err != nil {
		t.Fatal(err)
	}
	items := page.Items
	if len(items) != 3 {
		t.Fatalf("history length = %d, want three commits: %+v", len(items), items)
	}
	if page.Truncated {
		t.Fatal("three-entry history unexpectedly marked truncated")
	}
	if items[0].Hash != renameHash || items[0].Subject != "Rename source" {
		t.Fatalf("latest rename commit = %+v", items[0])
	}
	if items[1].Hash != editHash || items[1].Subject != "Update source" ||
		items[1].Kind != "text" || items[1].Added == nil || *items[1].Added != 2 ||
		items[1].Deleted == nil || *items[1].Deleted != 1 {
		t.Fatalf("text edit metadata = %+v, want +2/-1", items[1])
	}
	if items[2].Hash != firstHash || items[2].Kind != "text" ||
		items[2].Added == nil || *items[2].Added != 2 || items[2].Deleted == nil || *items[2].Deleted != 0 {
		t.Fatalf("initial file metadata = %+v, want +2/-0; rename was not followed", items[2])
	}
	for _, item := range items {
		if item.Author != "t" || item.Date == "" || len(item.Hash) != 40 {
			t.Fatalf("missing commit metadata: %+v", item)
		}
	}
	limited, err := FileHistory(ctx, dir, "src/main.ts", 1)
	if err != nil || len(limited.Items) != 1 || limited.Items[0].Hash != renameHash || !limited.Truncated {
		t.Fatalf("limited history = %+v, err %v", limited, err)
	}
	wildcard, err := FileHistory(ctx, dir, "src/*.ts", 10)
	if err != nil || len(wildcard.Items) != 0 {
		t.Fatalf("path metacharacters must be treated literally, got %+v, err %v", wildcard, err)
	}
}

func TestFileHistoryKeepsBinaryLineCountsUnknownAndRejectsUnsafeInput(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not available")
	}
	ctx := context.Background()
	dir := initRepo(t)
	run := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v: %s", args, err, out)
		}
	}
	write := func(data []byte) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, "image.bin"), data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	commit := func(subject string) {
		t.Helper()
		run("add", "-A")
		run("commit", "-q", "-m", subject)
	}
	write([]byte{0, 1, 2})
	commit("Add image")
	write([]byte{0, 1, 3, 4})
	commit("Update image")
	page, err := FileHistory(ctx, dir, "image.bin", 10)
	if err != nil || len(page.Items) != 2 {
		t.Fatalf("binary history = %+v, err %v", page, err)
	}
	if page.Items[0].Kind != "binary" || page.Items[0].Added != nil || page.Items[0].Deleted != nil {
		t.Fatalf("binary line counts must remain unknown: %+v", page.Items[0])
	}
	for _, path := range []string{"", "../image.bin", "src/../../image.bin", ":("} {
		if _, err := FileHistory(ctx, dir, path, 10); err == nil {
			t.Errorf("FileHistory path %q unexpectedly succeeded", path)
		}
	}
	if _, err := FileHistory(ctx, dir, "image.bin", 101); err == nil {
		t.Error("oversized page unexpectedly succeeded")
	}
}

func TestBranchSummariesReportsTipAndUpstreamCountsWithoutFetching(t *testing.T) {
	ctx := context.Background()
	dir := initRepo(t)
	runGit := func(args ...string) string {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v: %s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	commit := func(name, file string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, file), []byte(name+"\n"), 0600); err != nil {
			t.Fatal(err)
		}
		runGit("add", file)
		runGit("commit", "-q", "-m", name)
	}
	commit("base", "base.txt")
	base := runGit("rev-parse", "HEAD")
	main := runGit("branch", "--show-current")
	runGit("checkout", "-q", "-b", "feature/summary")
	commit("local feature", "local.txt")
	runGit("checkout", "-q", main)
	commit("remote feature", "remote.txt")
	remoteTip := runGit("rev-parse", "HEAD")
	runGit("update-ref", "refs/remotes/origin/feature/summary", remoteTip)
	runGit("remote", "add", "origin", "https://example.invalid/octo/repo.git")
	runGit("branch", "--set-upstream-to=origin/feature/summary", "feature/summary")
	runGit("branch", "no-upstream", base)
	currentBefore := runGit("rev-parse", "HEAD")

	items, truncated, err := BranchSummaries(ctx, dir, maxBranchSummaryItems)
	if err != nil {
		t.Fatal(err)
	}
	if truncated || len(items) != 3 {
		t.Fatalf("branch summary size = %d, truncated=%v, items=%+v", len(items), truncated, items)
	}
	var feature, noUpstream *BranchSummary
	for i := range items {
		switch items[i].Name {
		case "feature/summary":
			feature = &items[i]
		case "no-upstream":
			noUpstream = &items[i]
		}
	}
	if feature == nil || feature.Commit == "" || feature.LastCommitAt == "" || feature.Subject != "local feature" || feature.Upstream != "origin/feature/summary" {
		t.Fatalf("feature metadata = %+v", feature)
	}
	if feature.Ahead == nil || *feature.Ahead != 1 || feature.Behind == nil || *feature.Behind != 1 {
		t.Fatalf("feature upstream counts = %+v", feature)
	}
	if noUpstream == nil || noUpstream.Upstream != "" || noUpstream.Ahead != nil || noUpstream.Behind != nil {
		t.Fatalf("no-upstream metadata = %+v", noUpstream)
	}
	limited, wasTruncated, err := BranchSummaries(ctx, dir, 1)
	if err != nil || len(limited) != 1 || !wasTruncated {
		t.Fatalf("limited summaries = %+v, truncated=%v, err=%v", limited, wasTruncated, err)
	}
	if got := runGit("rev-parse", "HEAD"); got != currentBefore {
		t.Fatalf("read-only branch snapshot changed HEAD: before=%s after=%s", currentBefore, got)
	}
}
