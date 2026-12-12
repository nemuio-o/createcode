package worktree

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestPrepareIsolatedCloneUsesIndependentMetadataAndSafeCheckout(t *testing.T) {
	ctx := context.Background()
	fixtureRoot, err := os.MkdirTemp(os.TempDir(), "cciso-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(fixtureRoot) })
	source := initRepoAt(t, filepath.Join(fixtureRoot, "source"))
	if err := os.WriteFile(filepath.Join(source, ".gitattributes"), []byte("*.txt filter=fixture-secret\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(source, "tracked.txt"), []byte("first revision\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGit(t, source, "add", ".")
	runGit(t, source, "-c", "user.name=fixture", "-c", "user.email=fixture@example.invalid", "commit", "-m", "first")
	firstCommit := strings.TrimSpace(gitOutput(t, source, "rev-parse", "HEAD"))
	if err := os.WriteFile(filepath.Join(source, "tracked.txt"), []byte("second revision\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGit(t, source, "add", "tracked.txt")
	runGit(t, source, "-c", "user.name=fixture", "-c", "user.email=fixture@example.invalid", "commit", "-m", "second")
	sourceHead := strings.TrimSpace(gitOutput(t, source, "rev-parse", "HEAD"))
	linked := filepath.Join(fixtureRoot, "linked")
	if out, err := exec.Command("git", "-C", source, "worktree", "add", "--detach", linked, firstCommit).CombinedOutput(); err != nil {
		t.Fatalf("create linked worktree: %v: %s", err, out)
	}
	linkedHead := strings.TrimSpace(gitOutput(t, linked, "rev-parse", "HEAD"))
	if linkedHead != firstCommit {
		t.Fatalf("fixture worktree HEAD=%s want %s", linkedHead, firstCommit)
	}
	commonDir := strings.TrimSpace(gitOutput(t, linked, "rev-parse", "--git-common-dir"))
	if !filepath.IsAbs(commonDir) {
		commonDir = filepath.Join(linked, commonDir)
	}
	forbiddenRoot := filepath.Join(commonDir, "forbidden-isolates")
	if _, _, err := PrepareIsolatedClone(ctx, forbiddenRoot, linked, "must-not-write"); err == nil {
		t.Fatal("isolate clone root inside shared Git metadata was accepted")
	}
	if _, err := os.Lstat(forbiddenRoot); !os.IsNotExist(err) {
		t.Fatalf("invalid isolation root was created inside source Git metadata: %v", err)
	}

	root := filepath.Join(fixtureRoot, "isolation-root")
	attackerConfig := filepath.Join(fixtureRoot, "attacker.gitconfig")
	attackerTemplate := filepath.Join(fixtureRoot, "attacker-template")
	marker := filepath.Join(fixtureRoot, "host-filter-ran.marker")
	if err := os.Mkdir(attackerTemplate, 0o700); err != nil {
		t.Fatal(err)
	}
	hooks := filepath.Join(attackerTemplate, "hooks")
	if err := os.Mkdir(hooks, 0o700); err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS == "windows" {
		if err := os.WriteFile(filepath.Join(hooks, "post-checkout"), []byte("@echo off\r\necho hook > \""+marker+"\"\r\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	} else {
		if err := os.WriteFile(filepath.Join(hooks, "post-checkout"), []byte("#!/bin/sh\nprintf hook > '"+marker+"'\n"), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	filterCommand := "touch '" + marker + "'"
	if runtime.GOOS == "windows" {
		filterCommand = "cmd.exe /D /C echo filter > \"" + marker + "\""
	}
	cmd := exec.Command("git", "config", "--file", attackerConfig, "filter.fixture-secret.smudge", filterCommand)
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("write hostile global filter config: %v: %s", err, output)
	}
	oldConfig, hadConfig := os.LookupEnv("GIT_CONFIG_GLOBAL")
	oldNoSystem, hadNoSystem := os.LookupEnv("GIT_CONFIG_NOSYSTEM")
	oldTemplate, hadTemplate := os.LookupEnv("GIT_TEMPLATE_DIR")
	oldGitDir, hadGitDir := os.LookupEnv("GIT_DIR")
	t.Setenv("GIT_CONFIG_GLOBAL", attackerConfig)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "")
	t.Setenv("GIT_TEMPLATE_DIR", attackerTemplate)
	t.Setenv("GIT_DIR", filepath.Join(source, ".git"))
	path, created, err := PrepareIsolatedClone(ctx, root, linked, "unit-probe")
	if hadConfig {
		_ = os.Setenv("GIT_CONFIG_GLOBAL", oldConfig)
	} else {
		_ = os.Unsetenv("GIT_CONFIG_GLOBAL")
	}
	if hadNoSystem {
		_ = os.Setenv("GIT_CONFIG_NOSYSTEM", oldNoSystem)
	} else {
		_ = os.Unsetenv("GIT_CONFIG_NOSYSTEM")
	}
	if hadTemplate {
		_ = os.Setenv("GIT_TEMPLATE_DIR", oldTemplate)
	} else {
		_ = os.Unsetenv("GIT_TEMPLATE_DIR")
	}
	if hadGitDir {
		_ = os.Setenv("GIT_DIR", oldGitDir)
	} else {
		_ = os.Unsetenv("GIT_DIR")
	}
	if err != nil {
		t.Fatal(err)
	}
	if !created {
		t.Fatal("first preparation did not report a newly created clone")
	}
	if got := strings.TrimSpace(gitOutput(t, path, "rev-parse", "HEAD")); got != linkedHead {
		t.Fatalf("clone HEAD=%s want linked worktree HEAD %s", got, linkedHead)
	}
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatalf("host-side filter or template hook executed: marker stat err=%v", err)
	}
	if _, err := os.Stat(filepath.Join(path, ".git", "objects", "info", "alternates")); !os.IsNotExist(err) {
		t.Fatalf("clone has alternates: %v", err)
	}
	if remotes := strings.TrimSpace(gitOutput(t, path, "remote")); remotes != "" {
		t.Fatalf("clone remotes=%q want none", remotes)
	}
	cloneGit := mustLstat(t, filepath.Join(path, ".git"))
	if !cloneGit.IsDir() {
		t.Fatalf("clone .git is not an independent directory: mode=%v", cloneGit.Mode())
	}

	objectsDir := filepath.Join(commonDir, "objects")
	objectsBefore := countFiles(t, objectsDir)
	if err := os.WriteFile(filepath.Join(path, "clone-only.txt"), []byte("clone local\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGit(t, path, "add", "clone-only.txt")
	runGit(t, path, "-c", "user.name=fixture", "-c", "user.email=fixture@example.invalid", "commit", "-m", "clone local")
	if got := strings.TrimSpace(gitOutput(t, source, "rev-parse", "HEAD")); got != sourceHead {
		t.Fatalf("source HEAD changed to %s, want %s", got, sourceHead)
	}
	if got := strings.TrimSpace(gitOutput(t, source, "status", "--porcelain")); got != "" {
		t.Fatalf("source worktree changed: %q", got)
	}
	if objectsAfter := countFiles(t, objectsDir); objectsAfter != objectsBefore {
		t.Fatalf("source object count changed: before=%d after=%d", objectsBefore, objectsAfter)
	}

	reused, created, err := PrepareIsolatedClone(ctx, root, linked, "unit-probe")
	if err != nil {
		t.Fatal(err)
	}
	if created || reused != path {
		t.Fatalf("reuse path=%q created=%v; want %q and false", reused, created, path)
	}
	runGit(t, path, "remote", "add", "unexpected", "https://example.invalid/untrusted.git")
	if _, _, err := PrepareIsolatedClone(ctx, root, linked, "unit-probe"); err == nil || !strings.Contains(err.Error(), "unexpectedly has remotes") {
		t.Fatalf("existing clone with a remote was accepted: %v", err)
	}
	if err := RemoveIsolatedClone(root, linked, "unit-probe"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(path); !os.IsNotExist(err) {
		t.Fatalf("clone was not removed: %v", err)
	}
}

func gitOutput(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	output, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v in %s: %v: %s", args, dir, err, output)
	}
	return string(output)
}

func mustLstat(t *testing.T, path string) os.FileInfo {
	t.Helper()
	info, err := os.Lstat(path)
	if err != nil {
		t.Fatalf("lstat %s: %v", path, err)
	}
	return info
}

func countFiles(t *testing.T, root string) int {
	t.Helper()
	count := 0
	err := filepath.WalkDir(root, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !entry.IsDir() {
			count++
		}
		return nil
	})
	if err != nil {
		t.Fatalf("count files under %s: %v", root, err)
	}
	return count
}
