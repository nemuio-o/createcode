package worktree

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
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
	run("init")
	run("-c", "user.name=test", "-c", "user.email=test@example.com", "commit", "--allow-empty", "-m", "init")
	return dir
}

func TestCreateListRemove(t *testing.T) {
	repo := initRepo(t)
	ctx := context.Background()
	if !IsRepo(ctx, repo) {
		t.Fatal("expected a git repo")
	}
	dest, err := Create(ctx, repo, "agent-a")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(dest); err != nil {
		t.Fatalf("worktree not created: %v", err)
	}
	entries, err := List(ctx, repo)
	if err != nil || len(entries) < 2 {
		t.Fatalf("list = %v, err = %v", entries, err)
	}
	if err := Remove(ctx, repo, "agent-a", false); err != nil {
		t.Fatal(err)
	}
	// Duplicate name is rejected.
	if _, err := Create(ctx, repo, "agent-a/../x"); err == nil {
		t.Fatal("expected invalid name to be rejected")
	}
}

func TestSummarizeChangesSeparatesStagedUnstagedAndUntrackedFiles(t *testing.T) {
	repo := initRepo(t)
	for _, name := range []string{"tracked.txt", "second.txt"} {
		if err := os.WriteFile(filepath.Join(repo, name), []byte("base\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	runGit(t, repo, "add", ".")
	runGit(t, repo, "-c", "user.name=test", "-c", "user.email=test@example.com", "commit", "-m", "files")
	if err := os.WriteFile(filepath.Join(repo, "tracked.txt"), []byte("staged\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGit(t, repo, "add", "tracked.txt")
	if err := os.WriteFile(filepath.Join(repo, "tracked.txt"), []byte("unstaged too\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, "new.txt"), []byte("new\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	got, err := SummarizeChanges(context.Background(), repo)
	if err != nil {
		t.Fatal(err)
	}
	want := ChangeSummary{ChangedFiles: 2, StagedFiles: 1, UnstagedFiles: 1, UntrackedFiles: 1}
	if got != want {
		t.Fatalf("summary = %+v, want %+v", got, want)
	}
}

func TestSummarizeChangesCountsMergeConflicts(t *testing.T) {
	repo := initRepo(t)
	path := filepath.Join(repo, "conflict.txt")
	if err := os.WriteFile(path, []byte("base\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGit(t, repo, "add", "conflict.txt")
	runGit(t, repo, "-c", "user.name=test", "-c", "user.email=test@example.com", "commit", "-m", "base")
	hashBlob := func(content string) string {
		t.Helper()
		cmd := exec.Command("git", "hash-object", "-w", "--stdin")
		cmd.Dir = repo
		cmd.Stdin = strings.NewReader(content)
		out, err := cmd.Output()
		if err != nil {
			t.Fatalf("git hash-object: %v", err)
		}
		return strings.TrimSpace(string(out))
	}
	runGit(t, repo, "update-index", "--force-remove", "conflict.txt")
	indexInfo := fmt.Sprintf("100644 %s 1\tconflict.txt\n100644 %s 2\tconflict.txt\n100644 %s 3\tconflict.txt\n",
		hashBlob("base\n"), hashBlob("main\n"), hashBlob("other\n"))
	cmd := exec.Command("git", "update-index", "--index-info")
	cmd.Dir = repo
	cmd.Stdin = strings.NewReader(indexInfo)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git update-index --index-info: %v: %s", err, out)
	}
	status, err := git(context.Background(), repo, "status", "--porcelain=v1", "-z", "-uall")
	if err != nil || !strings.Contains(status, "UU conflict.txt") {
		t.Fatalf("fixture did not create an unmerged conflict: status=%q err=%v", status, err)
	}

	got, err := SummarizeChanges(context.Background(), repo)
	if err != nil {
		t.Fatal(err)
	}
	if got.ConflictFiles != 1 || got.ChangedFiles != 1 {
		t.Fatalf("summary = %+v, want one conflicted file", got)
	}
}

func TestRemoveRefusesDirty(t *testing.T) {
	repo := initRepo(t)
	ctx := context.Background()
	dest, err := Create(ctx, repo, "dirty")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dest, "change.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := Remove(ctx, repo, "dirty", false); err == nil {
		t.Fatal("expected refusal to remove a dirty worktree")
	}
	if err := Remove(ctx, repo, "dirty", true); err != nil {
		t.Fatalf("force remove failed: %v", err)
	}
}

func TestAssignBaseRefAndChangedFiles(t *testing.T) {
	repo := initRepo(t)
	ctx := context.Background()
	dest, err := Assign(ctx, repo, "w1", "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dest, "new.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	files, err := ChangedFiles(ctx, dest, "")
	if err != nil || len(files) != 1 || files[0] != "new.txt" {
		t.Fatalf("changed files = %v, err = %v", files, err)
	}
	// A leading dot in the name is rejected.
	if _, err := Assign(ctx, repo, ".hidden", "HEAD"); err == nil {
		t.Fatal("expected leading-dot name to be rejected")
	}
}

func TestRemoveRejectsInvalidAndEscapingNames(t *testing.T) {
	repo := initRepo(t)
	ctx := context.Background()
	dest, err := Create(ctx, repo, "ok")
	if err != nil {
		t.Fatal(err)
	}
	sentinel := filepath.Join(repo, "sentinel.txt")
	if err := os.WriteFile(sentinel, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"", ".", "..", "../ok", "a/b", `a\b`, "C:", ".hidden", "with space"} {
		if err := Remove(ctx, repo, bad, true); err == nil {
			t.Errorf("expected Remove(%q) to be rejected", bad)
		}
	}
	if _, err := os.Stat(sentinel); err != nil {
		t.Fatal("a file outside the managed dir was removed")
	}
	if _, err := os.Stat(dest); err != nil {
		t.Fatal("the valid worktree was removed by an invalid call")
	}
	if err := Remove(ctx, repo, "ok", false); err != nil {
		t.Fatalf("valid removal failed: %v", err)
	}
}

func TestRemoveForceStaysConfined(t *testing.T) {
	repo := initRepo(t)
	ctx := context.Background()
	dest, err := Create(ctx, repo, "dirty2")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dest, "x.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := Remove(ctx, repo, "dirty2", true); err != nil {
		t.Fatalf("force remove of a managed dirty worktree failed: %v", err)
	}
	if err := Remove(ctx, repo, "../escape", true); err == nil {
		t.Fatal("force must not bypass name validation")
	}
}

func TestResolveRefAndCommittedChanges(t *testing.T) {
	repo := initRepo(t)
	ctx := context.Background()
	base, err := ResolveRef(ctx, repo, "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ResolveRef(ctx, repo, "does-not-exist"); err == nil {
		t.Fatal("expected invalid ref to error")
	}
	dest, err := Assign(ctx, repo, "c1", base)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dest, "committed.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitRun := func(args ...string) {
		cmd := exec.Command("git", args...)
		cmd.Dir = dest
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v: %s", args, err, out)
		}
	}
	gitRun("add", "committed.txt")
	gitRun("-c", "user.name=t", "-c", "user.email=t@e", "commit", "-q", "-m", "c")
	files, err := ChangedFiles(ctx, dest, base)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, f := range files {
		if f == "committed.txt" {
			found = true
		}
	}
	if !found {
		t.Fatalf("committed change not detected: %v", files)
	}
}

func TestCreateFailsOutsideRepo(t *testing.T) {
	if _, err := Create(context.Background(), t.TempDir(), "x"); err == nil {
		t.Fatal("expected failure outside a git repo")
	}
}

func initRepoAt(t *testing.T, dir string) string {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	run := func(args ...string) {
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v: %s", args, err, out)
		}
	}
	run("init")
	run("-c", "user.name=test", "-c", "user.email=test@example.com", "commit", "--allow-empty", "-m", "init")
	return dir
}

func TestExists(t *testing.T) {
	repo := initRepo(t)
	ctx := context.Background()
	if ok, err := Exists(ctx, repo, "nope"); err != nil || ok {
		t.Fatalf("Exists(nope) = %v, %v", ok, err)
	}
	if _, err := Create(ctx, repo, "e1"); err != nil {
		t.Fatal(err)
	}
	if ok, err := Exists(ctx, repo, "e1"); err != nil || !ok {
		t.Fatalf("Exists(e1) = %v, %v", ok, err)
	}
	if err := Remove(ctx, repo, "e1", false); err != nil {
		t.Fatal(err)
	}
	if ok, err := Exists(ctx, repo, "e1"); err != nil || ok {
		t.Fatalf("Exists(e1) after remove = %v, %v", ok, err)
	}
}

func TestPathWithSpaces(t *testing.T) {
	base := t.TempDir()
	repo := initRepoAt(t, filepath.Join(base, "repo with space"))
	ctx := context.Background()
	dest, err := Create(ctx, repo, "sp")
	if err != nil {
		t.Fatalf("create under a path with spaces failed: %v", err)
	}
	if _, err := os.Stat(dest); err != nil {
		t.Fatalf("worktree not created: %v", err)
	}
}

// makeDirLink creates a directory symlink, falling back to a Windows junction,
// and skips the test when the environment cannot create either.
func makeDirLink(t *testing.T, link, target string) {
	t.Helper()
	if err := os.Symlink(target, link); err == nil {
		return
	}
	if runtime.GOOS == "windows" {
		cmd := exec.Command("cmd", "/c", "mklink", "/J", link, target)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Skipf("symlink/junction unavailable: %v (%s)", err, out)
		}
		return
	}
	t.Skip("symlinks unavailable")
}

func TestManagedRootRejectsSymlinkEscape(t *testing.T) {
	base := t.TempDir()
	repo := initRepoAt(t, filepath.Join(base, "repo"))
	outside := filepath.Join(base, "outside")
	if err := os.MkdirAll(outside, 0o755); err != nil {
		t.Fatal(err)
	}
	makeDirLink(t, filepath.Join(repo, ".createcode"), outside)
	ctx := context.Background()
	if _, err := Create(ctx, repo, "x"); err == nil {
		t.Fatal("expected creation to be refused when .createcode escapes the repo")
	}
	// The refused call must not have written anything to the external target.
	if _, err := os.Lstat(filepath.Join(outside, "worktrees")); !os.IsNotExist(err) {
		t.Fatal("a worktrees directory was created outside the repository")
	}
}

func TestManagedRootRejectsWorktreesSymlinkEscape(t *testing.T) {
	base := t.TempDir()
	repo := initRepoAt(t, filepath.Join(base, "repo"))
	outside := filepath.Join(base, "outside")
	if err := os.MkdirAll(outside, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(repo, ".createcode"), 0o755); err != nil {
		t.Fatal(err)
	}
	makeDirLink(t, filepath.Join(repo, ".createcode", "worktrees"), outside)
	ctx := context.Background()
	if _, err := Create(ctx, repo, "x"); err == nil {
		t.Fatal("expected creation to be refused when worktrees escapes the repo")
	}
	entries, err := os.ReadDir(outside)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("the external target was written to: %v", entries)
	}
}

func TestRemoveDoesNotFollowWorktreeSymlink(t *testing.T) {
	repo := initRepo(t)
	ctx := context.Background()
	destA, err := Create(ctx, repo, "a")
	if err != nil {
		t.Fatal(err)
	}
	destB, err := Create(ctx, repo, "b")
	if err != nil {
		t.Fatal(err)
	}
	// Replace worktree A's directory with a link to worktree B.
	if err := os.RemoveAll(destA); err != nil {
		t.Fatal(err)
	}
	makeDirLink(t, destA, destB)
	if err := Remove(ctx, repo, "a", true); err == nil {
		t.Fatal("expected removal of a symlinked worktree path to be refused")
	}
	if _, err := os.Stat(filepath.Join(destB, ".git")); err != nil {
		t.Fatal("the unrelated worktree B was removed or damaged")
	}
}

// makeJunction creates a Windows directory junction and skips elsewhere.
func makeJunction(t *testing.T, link, target string) {
	t.Helper()
	if runtime.GOOS != "windows" {
		t.Skip("junctions are Windows-only")
	}
	cmd := exec.Command("cmd", "/c", "mklink", "/J", link, target)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Skipf("junction unavailable: %v (%s)", err, out)
	}
}

func TestManagedRootRejectsJunctionEscape(t *testing.T) {
	base := t.TempDir()
	repo := initRepoAt(t, filepath.Join(base, "repo"))
	outside := filepath.Join(base, "outside")
	if err := os.MkdirAll(outside, 0o755); err != nil {
		t.Fatal(err)
	}
	makeJunction(t, filepath.Join(repo, ".createcode"), outside)
	ctx := context.Background()
	if _, err := Create(ctx, repo, "x"); err == nil {
		t.Fatal("expected creation to be refused when .createcode is a junction escaping the repo")
	}
	if _, err := os.Lstat(filepath.Join(outside, "worktrees")); !os.IsNotExist(err) {
		t.Fatal("a worktrees directory was created outside the repository via the junction")
	}
}

func TestRemoveDoesNotFollowJunction(t *testing.T) {
	repo := initRepo(t)
	ctx := context.Background()
	destA, err := Create(ctx, repo, "ja")
	if err != nil {
		t.Fatal(err)
	}
	destB, err := Create(ctx, repo, "jb")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(destA); err != nil {
		t.Fatal(err)
	}
	makeJunction(t, destA, destB)
	if err := Remove(ctx, repo, "ja", true); err == nil {
		t.Fatal("expected removal of a junction worktree path to be refused")
	}
	if _, err := os.Stat(filepath.Join(destB, ".git")); err != nil {
		t.Fatal("the unrelated worktree B was removed or damaged")
	}
}

func TestChangedFilesCommittedRenameIncludesOldPath(t *testing.T) {
	repo := initRepo(t)
	ctx := context.Background()
	if err := os.WriteFile(filepath.Join(repo, "old.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGit(t, repo, "add", "-A")
	runGit(t, repo, "-c", "user.name=t", "-c", "user.email=t@e", "commit", "-q", "-m", "add old")
	base, err := ResolveRef(ctx, repo, "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	dest, err := Assign(ctx, repo, "ren", base)
	if err != nil {
		t.Fatal(err)
	}
	runGit(t, dest, "mv", "old.txt", "new name.txt")
	runGit(t, dest, "-c", "user.name=t", "-c", "user.email=t@e", "commit", "-q", "-m", "rename")
	files, err := ChangedFiles(ctx, dest, base)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]bool{}
	for _, f := range files {
		got[f] = true
	}
	if !got["old.txt"] || !got["new name.txt"] {
		t.Fatalf("committed rename must report both paths, got %v", files)
	}
}

func TestChangedFilesCommittedRenameConflictsWithEdit(t *testing.T) {
	repo := initRepo(t)
	ctx := context.Background()
	if err := os.WriteFile(filepath.Join(repo, "old.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGit(t, repo, "add", "-A")
	runGit(t, repo, "-c", "user.name=t", "-c", "user.email=t@e", "commit", "-q", "-m", "add old")
	base, err := ResolveRef(ctx, repo, "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	w1, err := Assign(ctx, repo, "w1", base)
	if err != nil {
		t.Fatal(err)
	}
	w2, err := Assign(ctx, repo, "w2", base)
	if err != nil {
		t.Fatal(err)
	}
	runGit(t, w1, "mv", "old.txt", "renamed.txt")
	runGit(t, w1, "-c", "user.name=t", "-c", "user.email=t@e", "commit", "-q", "-m", "rename")
	if err := os.WriteFile(filepath.Join(w2, "old.txt"), []byte("edited"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGit(t, w2, "-c", "user.name=t", "-c", "user.email=t@e", "commit", "-q", "-am", "edit")
	f1, err := ChangedFiles(ctx, w1, base)
	if err != nil {
		t.Fatal(err)
	}
	f2, err := ChangedFiles(ctx, w2, base)
	if err != nil {
		t.Fatal(err)
	}
	in1 := contains(f1, "old.txt")
	in2 := contains(f2, "old.txt")
	if !in1 || !in2 {
		t.Fatalf("rename vs edit must both report old.txt: w1=%v w2=%v", f1, f2)
	}
}

func TestInsideDirBoundary(t *testing.T) {
	sep := string(filepath.Separator)
	repo := filepath.Join("C:", "repo")
	cases := []struct {
		parent, child string
		want          bool
	}{
		{repo, filepath.Join(repo, ".createcode", "worktrees"), true},
		{repo, filepath.Join(repo, ".createcode", "worktrees", "par-x"), true},
		{repo, repo, false},
		{repo, filepath.Join(repo, "..", "outside"), false},
		{repo, filepath.Join(repo, "..", "repo2"), false},
		{filepath.Join(repo, ".createcode", "worktrees"), filepath.Join(repo, ".createcode", "worktrees") + sep + ".." + sep + "escape", false},
	}
	for _, c := range cases {
		if got := insideDir(c.parent, c.child); got != c.want {
			t.Errorf("insideDir(%q, %q) = %v, want %v", c.parent, c.child, got, c.want)
		}
	}
}

func TestRemoveRefusesWhenStatusUnavailable(t *testing.T) {
	repo := initRepo(t)
	ctx := context.Background()
	dest, err := Create(ctx, repo, "noGit")
	if err != nil {
		t.Fatal(err)
	}
	// Break the worktree's link to its git dir so `git status` fails while the
	// worktree is still registered in the main repo.
	if err := os.Remove(filepath.Join(dest, ".git")); err != nil {
		t.Fatal(err)
	}
	if err := Remove(ctx, repo, "noGit", false); err == nil {
		t.Fatal("expected removal to abort when status cannot be determined")
	}
	if _, err := os.Stat(dest); err != nil {
		t.Fatal("worktree was removed despite unknown status")
	}
}

func TestChangedFilesSpecialNamesRenameDelete(t *testing.T) {
	repo := initRepo(t)
	ctx := context.Background()
	base, err := ResolveRef(ctx, repo, "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	dest, err := Assign(ctx, repo, "sp2", base)
	if err != nil {
		t.Fatal(err)
	}
	gitRun := func(args ...string) {
		cmd := exec.Command("git", args...)
		cmd.Dir = dest
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v: %s", args, err, out)
		}
	}
	// Committed file, then renamed; plus a deleted file; plus untracked with a space.
	if err := os.WriteFile(filepath.Join(dest, "old.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dest, "gone.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitRun("add", "-A")
	gitRun("-c", "user.name=t", "-c", "user.email=t@e", "commit", "-q", "-m", "add")
	gitRun("mv", "old.txt", "new name.txt")
	gitRun("rm", "gone.txt")
	if err := os.WriteFile(filepath.Join(dest, "untracked file.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	files, err := ChangedFiles(ctx, dest, base)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]bool{"new name.txt": false, "gone.txt": false, "untracked file.txt": false}
	for _, f := range files {
		if _, ok := want[f]; ok {
			want[f] = true
		}
	}
	for f, seen := range want {
		if !seen {
			t.Fatalf("missing %q in %v", f, files)
		}
	}
}

func runGit(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v: %s", args, err, out)
	}
}

func contains(list []string, want string) bool {
	for _, s := range list {
		if s == want {
			return true
		}
	}
	return false
}
