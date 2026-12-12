package main

import (
	"archive/zip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/nemuio-o/createcode/internal/update"
)

func testRepoRoot(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte("module test\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "README.md"), []byte("# test readme\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "LICENSE"), []byte("test license\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return root
}

func fakeBuild(content string) func(string) error {
	return func(exePath string) error {
		return os.WriteFile(exePath, []byte(content), 0o644)
	}
}

func noExternalCalls() (func(string) (string, error), func(string, ...string) error) {
	lookPath := func(string) (string, error) {
		panic("LookPath called without -publish")
	}
	runCommand := func(string, ...string) error {
		panic("RunCommand called without -publish")
	}
	return lookPath, runCommand
}

func TestRunGeneratesArtifactsWithoutChangelog(t *testing.T) {
	root := testRepoRoot(t)
	outDir := filepath.Join(t.TempDir(), "dist")
	notesPath := filepath.Join(t.TempDir(), "notes.md")
	if err := os.WriteFile(notesPath, []byte("release notes here\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 10, 26, 1, 2, 3, 0, time.UTC)
	lookPath, runCommand := noExternalCalls()

	res, err := run(options{
		Version:    "v1.2.3",
		OutDir:     outDir,
		NotesPath:  notesPath,
		RepoRoot:   root,
		Now:        func() time.Time { return now },
		LookPath:   lookPath,
		RunCommand: runCommand,
		Build:      fakeBuild("fake exe v1.2.3"),
	})
	if err != nil {
		t.Fatal(err)
	}

	exeName := "createcode_v1.2.3_windows_amd64.exe"
	zipName := "createcode_v1.2.3_windows_amd64.zip"
	if filepath.Base(res.Exe) != exeName || filepath.Base(res.Zip) != zipName {
		t.Fatalf("unexpected names: exe=%s zip=%s", res.Exe, res.Zip)
	}
	for _, path := range []string{res.Exe, res.Zip, res.SHA256File, res.ManifestFile} {
		if _, err := os.Stat(path); err != nil {
			t.Fatalf("missing artifact %s: %v", path, err)
		}
	}
	if res.Manifest.Version != "v1.2.3" {
		t.Fatalf("version = %q", res.Manifest.Version)
	}
	wantURL := "https://github.com/nemuio-o/createcode/releases/download/v1.2.3/" + zipName
	if res.Manifest.URL != wantURL {
		t.Fatalf("url = %q, want %q", res.Manifest.URL, wantURL)
	}
	if res.Manifest.Notes != "release notes here\n" {
		t.Fatalf("notes = %q", res.Manifest.Notes)
	}
	if res.Manifest.PublishedAt != "2026-10-26T01:02:03Z" {
		t.Fatalf("publishedAt = %q", res.Manifest.PublishedAt)
	}

	zipHash, err := fileSHA256(res.Zip)
	if err != nil {
		t.Fatal(err)
	}
	if res.Manifest.Sha256 != zipHash {
		t.Fatalf("manifest sha256 = %s, zip sha256 = %s", res.Manifest.Sha256, zipHash)
	}
	shaData, err := os.ReadFile(res.SHA256File)
	if err != nil {
		t.Fatal(err)
	}
	if want := zipHash + "  " + zipName + "\n"; string(shaData) != want {
		t.Fatalf("sha256 file = %q, want %q", string(shaData), want)
	}

	names := zipNames(t, res.Zip)
	if want := []string{exeName, "createcode-server.exe", "README.md", "LICENSE"}; !reflect.DeepEqual(names, want) {
		t.Fatalf("zip entries = %v, want %v", names, want)
	}

	manifestData, err := os.ReadFile(res.ManifestFile)
	if err != nil {
		t.Fatal(err)
	}
	var manifest update.Manifest
	if err := json.Unmarshal(manifestData, &manifest); err != nil {
		t.Fatal(err)
	}
	if manifest != res.Manifest {
		t.Fatalf("manifest file = %+v, result = %+v", manifest, res.Manifest)
	}
	var raw map[string]any
	if err := json.Unmarshal(manifestData, &raw); err != nil {
		t.Fatal(err)
	}
	if len(raw) != 5 {
		t.Fatalf("manifest keys = %v", raw)
	}
}

func TestRunIncludesChangelog(t *testing.T) {
	root := testRepoRoot(t)
	if err := os.WriteFile(filepath.Join(root, "CHANGELOG.md"), []byte("# Changelog\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	outDir := filepath.Join(t.TempDir(), "dist")
	lookPath, runCommand := noExternalCalls()

	res, err := run(options{
		Version:    "v2.0.0",
		OutDir:     outDir,
		RepoRoot:   root,
		Now:        func() time.Time { return time.Date(2026, 10, 26, 0, 0, 0, 0, time.UTC) },
		LookPath:   lookPath,
		RunCommand: runCommand,
		Build:      fakeBuild("fake exe v2.0.0"),
	})
	if err != nil {
		t.Fatal(err)
	}
	names := zipNames(t, res.Zip)
	want := []string{
		"createcode_v2.0.0_windows_amd64.exe",
		"createcode-server.exe",
		"README.md",
		"LICENSE",
		"CHANGELOG.md",
	}
	if !reflect.DeepEqual(names, want) {
		t.Fatalf("zip entries = %v, want %v", names, want)
	}
	if res.Manifest.Notes != "" {
		t.Fatalf("notes = %q", res.Manifest.Notes)
	}
}

func TestRunPublishCallsGh(t *testing.T) {
	root := testRepoRoot(t)
	outDir := filepath.Join(t.TempDir(), "dist")
	notesPath := filepath.Join(t.TempDir(), "notes.md")
	if err := os.WriteFile(notesPath, []byte("notes\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	var gotName string
	var gotArgs []string

	res, err := run(options{
		Version:    "v1.0.0",
		OutDir:     outDir,
		NotesPath:  notesPath,
		RepoRoot:   root,
		Publish:    true,
		Now:        func() time.Time { return time.Date(2026, 10, 26, 0, 0, 0, 0, time.UTC) },
		LookPath:   func(string) (string, error) { return `C:\tools\gh.exe`, nil },
		RunCommand: func(name string, args ...string) error { gotName = name; gotArgs = args; return nil },
		Build:      fakeBuild("fake exe v1.0.0"),
		CheckPublish: func(root, tag string) error {
			if root != filepath.Clean(root) || tag != "v1.0.0" {
				t.Fatalf("publish check root=%q tag=%q", root, tag)
			}
			return nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if gotName != `C:\tools\gh.exe` {
		t.Fatalf("gh name = %q", gotName)
	}
	if len(gotArgs) < 5 || gotArgs[0] != "release" || gotArgs[1] != "create" || gotArgs[2] != "v1.0.0" {
		t.Fatalf("gh args = %v", gotArgs)
	}
	if !containsArg(gotArgs, "--verify-tag") {
		t.Fatalf("gh args lack --verify-tag: %v", gotArgs)
	}
	if gotArgs[3] != res.Zip || gotArgs[4] != res.SHA256File {
		t.Fatalf("gh args = %v, zip = %s, sha = %s", gotArgs, res.Zip, res.SHA256File)
	}
	wantNotes, err := filepath.Abs(notesPath)
	if err != nil {
		t.Fatal(err)
	}
	if !containsPair(gotArgs, "--notes-file", wantNotes) {
		t.Fatalf("gh args lack notes file: %v", gotArgs)
	}
}

func containsArg(args []string, want string) bool {
	for _, arg := range args {
		if arg == want {
			return true
		}
	}
	return false
}

func TestRequireTagAtHeadRequiresPushedMatchingTagAndCleanTree(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git unavailable")
	}
	root := t.TempDir()
	remote := filepath.Join(t.TempDir(), "origin.git")
	runGit := func(dir string, args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v: %s", args, err, out)
		}
	}
	runGit(t.TempDir(), "init", "--bare", remote)
	runGit(root, "init")
	runGit(root, "config", "user.email", "release-test@example.invalid")
	runGit(root, "config", "user.name", "Release Test")
	if err := os.WriteFile(filepath.Join(root, "source.txt"), []byte("release source\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	runGit(root, "add", "source.txt")
	runGit(root, "commit", "-m", "release source")
	runGit(root, "tag", "v1.0.0")
	runGit(root, "remote", "add", "origin", remote)
	runGit(root, "push", "origin", "HEAD:refs/heads/master", "refs/tags/v1.0.0")
	if err := requireTagAtHead(root, "v1.0.0"); err != nil {
		t.Fatalf("matching pushed tag rejected: %v", err)
	}
	if err := os.WriteFile(filepath.Join(root, "untracked.txt"), []byte("dirty\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := requireCleanCheckout(root); err == nil {
		t.Fatal("dirty checkout was accepted")
	}
}

func TestRunPublishWithoutGhFailsBeforeBuild(t *testing.T) {
	root := testRepoRoot(t)
	built := false
	_, err := run(options{
		Version:  "v1.0.0",
		OutDir:   filepath.Join(t.TempDir(), "dist"),
		RepoRoot: root,
		Publish:  true,
		LookPath: func(string) (string, error) { return "", errors.New("not found") },
		Build:    func(string) error { built = true; return nil },
	})
	if err == nil || !strings.Contains(err.Error(), "gh") {
		t.Fatalf("error = %v", err)
	}
	if built {
		t.Fatal("build ran even though gh was missing")
	}
}

func TestRunRejectsInvalidVersion(t *testing.T) {
	for _, version := range []string{"", "v", "1.2.3", " v1.2.3", "v1.2.3 ", "v1/2"} {
		t.Run(version, func(t *testing.T) {
			root := testRepoRoot(t)
			built := false
			_, err := run(options{
				Version:  version,
				OutDir:   filepath.Join(t.TempDir(), "dist"),
				RepoRoot: root,
				Build:    func(string) error { built = true; return nil },
			})
			if err == nil {
				t.Fatal("expected an error")
			}
			if built {
				t.Fatal("build ran for an invalid version")
			}
		})
	}
	for _, version := range []string{"v1.2.3", "v1.2.3-rc.1", "v0.0.0-test"} {
		if err := validateVersion(version); err != nil {
			t.Fatalf("validateVersion(%q) = %v", version, err)
		}
	}
}

func TestRunMissingNotesFile(t *testing.T) {
	root := testRepoRoot(t)
	_, err := run(options{
		Version:   "v1.0.0",
		OutDir:    filepath.Join(t.TempDir(), "dist"),
		NotesPath: filepath.Join(t.TempDir(), "missing.md"),
		RepoRoot:  root,
		Build:     fakeBuild("fake"),
	})
	if err == nil {
		t.Fatal("expected an error")
	}
}

func TestVerifyArtifactDetectsMismatch(t *testing.T) {
	root := testRepoRoot(t)
	res, err := run(options{
		Version:  "v1.0.0",
		OutDir:   filepath.Join(t.TempDir(), "dist"),
		RepoRoot: root,
		Now:      func() time.Time { return time.Date(2026, 10, 26, 0, 0, 0, 0, time.UTC) },
		Build:    fakeBuild("fake exe"),
	})
	if err != nil {
		t.Fatal(err)
	}
	manifest := res.Manifest
	manifest.Sha256 = strings.Repeat("0", 64)
	if err := verifyArtifact(res.Zip, manifest, filepath.Base(res.Exe), res.Exe); err == nil {
		t.Fatal("expected a mismatch error")
	}
}

func zipNames(t *testing.T, path string) []string {
	t.Helper()
	zr, err := zip.OpenReader(path)
	if err != nil {
		t.Fatal(err)
	}
	defer zr.Close()
	var names []string
	for _, f := range zr.File {
		names = append(names, f.Name)
	}
	return names
}

func containsPair(args []string, key, value string) bool {
	for i := 0; i+1 < len(args); i++ {
		if args[i] == key && args[i+1] == value {
			return true
		}
	}
	return false
}

func TestSHA256FileFormat(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "a.bin")
	if err := os.WriteFile(path, []byte("abc"), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := fileSHA256(path)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256([]byte("abc"))
	if got != hex.EncodeToString(sum[:]) {
		t.Fatalf("hash = %s", got)
	}
}
