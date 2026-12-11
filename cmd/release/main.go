package main

import (
	"archive/zip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/nemuio-o/createcode/internal/update"
)

const (
	repoSlug       = "nemuio-o/createcode"
	releaseBaseURL = "https://github.com/" + repoSlug + "/releases/download"
	defaultOutDir  = "dist"
)

type options struct {
	Version      string
	OutDir       string
	NotesPath    string
	RepoRoot     string
	Publish      bool
	Now          func() time.Time
	LookPath     func(string) (string, error)
	RunCommand   func(name string, args ...string) error
	Build        func(exePath string) error
	BuildServer  func(exePath string) error
	CheckPublish func(root, tag string) error
}

type result struct {
	Exe          string
	Server       string
	Zip          string
	SHA256File   string
	ManifestFile string
	Manifest     update.Manifest
}

func main() {
	version := flag.String("version", "", "release version including the leading v (for example v1.2.3)")
	out := flag.String("out", defaultOutDir, "output directory")
	publish := flag.Bool("publish", false, "create the GitHub Release with gh (requires gh)")
	notes := flag.String("notes", "", "file whose contents become the manifest notes")
	flag.Parse()

	res, err := run(options{
		Version:   *version,
		OutDir:    *out,
		NotesPath: *notes,
		Publish:   *publish,
	})
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
	fmt.Fprintf(os.Stdout, "exe:      %s\n", res.Exe)
	fmt.Fprintf(os.Stdout, "server:   %s\n", res.Server)
	fmt.Fprintf(os.Stdout, "zip:      %s\n", res.Zip)
	fmt.Fprintf(os.Stdout, "sha256:   %s\n", res.Manifest.Sha256)
	fmt.Fprintf(os.Stdout, "checksum: %s\n", res.SHA256File)
	fmt.Fprintf(os.Stdout, "manifest: %s\n", res.ManifestFile)
}

func run(opts options) (result, error) {
	if opts.Now == nil {
		opts.Now = time.Now
	}
	if opts.LookPath == nil {
		opts.LookPath = exec.LookPath
	}
	if opts.RunCommand == nil {
		opts.RunCommand = runCommand
	}

	if err := validateVersion(opts.Version); err != nil {
		return result{}, err
	}

	root, err := findRepoRoot(opts.RepoRoot)
	if err != nil {
		return result{}, err
	}
	if opts.OutDir == "" {
		opts.OutDir = defaultOutDir
	}
	outDir := opts.OutDir
	if !filepath.IsAbs(outDir) {
		outDir = filepath.Join(root, outDir)
	}

	notesText, err := readNotes(opts.NotesPath)
	if err != nil {
		return result{}, err
	}

	var ghPath string
	if opts.Publish {
		ghPath, err = opts.LookPath("gh")
		if err != nil {
			return result{}, errors.New("gh が見つかりません（-publish には GitHub CLI が必要です）")
		}
		checkPublish := opts.CheckPublish
		if checkPublish == nil {
			checkPublish = func(root, tag string) error {
				if err := requireCleanCheckout(root); err != nil {
					return err
				}
				return requireTagAtHead(root, tag)
			}
		}
		if err := checkPublish(root, opts.Version); err != nil {
			return result{}, err
		}
	}

	if err := os.MkdirAll(outDir, 0o755); err != nil {
		return result{}, err
	}

	version := opts.Version
	exeName := fmt.Sprintf("createcode_%s_windows_amd64.exe", version)
	zipName := fmt.Sprintf("createcode_%s_windows_amd64.zip", version)
	exePath := filepath.Join(outDir, exeName)
	serverPath := filepath.Join(outDir, "createcode-server.exe")
	zipPath := filepath.Join(outDir, zipName)
	shaPath := zipPath + ".sha256"
	manifestPath := filepath.Join(outDir, fmt.Sprintf("createcode_%s_update.json", version))

	customBuild := opts.Build != nil
	if opts.Build == nil {
		opts.Build = func(exePath string) error {
			return buildBinary(root, version, exePath)
		}
	}
	buildServer := opts.BuildServer
	if buildServer == nil {
		if customBuild {
			buildServer = opts.Build
		} else {
			buildServer = func(exePath string) error {
				return buildServerBinary(root, version, exePath)
			}
		}
	}
	if err := opts.Build(exePath); err != nil {
		return result{}, fmt.Errorf("build failed: %w", err)
	}
	if _, err := os.Stat(exePath); err != nil {
		return result{}, fmt.Errorf("build did not produce %s: %w", exePath, err)
	}
	if err := buildServer(serverPath); err != nil {
		return result{}, fmt.Errorf("server build failed: %w", err)
	}
	if _, err := os.Stat(serverPath); err != nil {
		return result{}, fmt.Errorf("server build did not produce %s: %w", serverPath, err)
	}

	entries := []zipEntry{
		{path: exePath, name: exeName, mode: 0o755},
		{path: serverPath, name: "createcode-server.exe", mode: 0o755},
		{path: filepath.Join(root, "README.md"), name: "README.md", mode: 0o644},
		{path: filepath.Join(root, "LICENSE"), name: "LICENSE", mode: 0o644},
	}
	changelog := filepath.Join(root, "CHANGELOG.md")
	if _, err := os.Stat(changelog); err == nil {
		entries = append(entries, zipEntry{path: changelog, name: "CHANGELOG.md", mode: 0o644})
	} else if !os.IsNotExist(err) {
		return result{}, err
	}
	if err := createZip(zipPath, entries); err != nil {
		return result{}, err
	}

	zipHash, err := fileSHA256(zipPath)
	if err != nil {
		return result{}, err
	}
	if err := os.WriteFile(shaPath, []byte(fmt.Sprintf("%s  %s\n", zipHash, zipName)), 0o644); err != nil {
		return result{}, err
	}

	manifest := update.Manifest{
		Version:     version,
		URL:         fmt.Sprintf("%s/%s/%s", releaseBaseURL, version, zipName),
		Notes:       notesText,
		PublishedAt: opts.Now().UTC().Format(time.RFC3339),
		Sha256:      zipHash,
	}
	if err := verifyArtifact(zipPath, manifest, exeName, exePath); err != nil {
		return result{}, err
	}

	data, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		return result{}, err
	}
	if err := os.WriteFile(manifestPath, append(data, '\n'), 0o644); err != nil {
		return result{}, err
	}

	res := result{
		Exe:          exePath,
		Server:       serverPath,
		Zip:          zipPath,
		SHA256File:   shaPath,
		ManifestFile: manifestPath,
		Manifest:     manifest,
	}

	if opts.Publish {
		args := []string{"release", "create", version, zipPath, shaPath, manifestPath, "--title", version, "--verify-tag"}
		if opts.NotesPath != "" {
			absNotes, err := filepath.Abs(opts.NotesPath)
			if err != nil {
				return result{}, err
			}
			args = append(args, "--notes-file", absNotes)
		} else {
			args = append(args, "--notes", notesText)
		}
		if err := opts.RunCommand(ghPath, args...); err != nil {
			return result{}, fmt.Errorf("gh release create failed: %w", err)
		}
	}

	return res, nil
}

func requireCleanCheckout(root string) error {
	cmd := exec.Command("git", "status", "--porcelain", "--untracked-files=all")
	cmd.Dir = root
	out, err := cmd.Output()
	if err != nil {
		return fmt.Errorf("check release checkout: %w", err)
	}
	if strings.TrimSpace(string(out)) != "" {
		return errors.New("refusing to publish from a dirty checkout; commit or stash all tracked and untracked changes first")
	}
	return nil
}

func requireTagAtHead(root, tag string) error {
	cmd := exec.Command("git", "rev-parse", "--verify", "refs/tags/"+tag+"^{commit}")
	cmd.Dir = root
	out, err := cmd.Output()
	if err != nil {
		return fmt.Errorf("refusing to publish: local tag %s must exist and point to HEAD", tag)
	}
	commit := strings.TrimSpace(string(out))
	headCmd := exec.Command("git", "rev-parse", "HEAD")
	headCmd.Dir = root
	head, err := headCmd.Output()
	if err != nil || commit != strings.TrimSpace(string(head)) {
		return fmt.Errorf("refusing to publish: local tag %s must point to HEAD", tag)
	}
	remoteCmd := exec.Command("git", "ls-remote", "origin", "refs/tags/"+tag, "refs/tags/"+tag+"^{}")
	remoteCmd.Dir = root
	remote, err := remoteCmd.Output()
	if err != nil {
		return fmt.Errorf("check remote release tag %s: %w", tag, err)
	}
	remoteCommit := ""
	for _, line := range strings.Split(string(remote), "\n") {
		fields := strings.Fields(line)
		if len(fields) == 2 && (fields[1] == "refs/tags/"+tag+"^{}" || fields[1] == "refs/tags/"+tag) {
			remoteCommit = fields[0]
			if fields[1] == "refs/tags/"+tag+"^{}" {
				break
			}
		}
	}
	if remoteCommit == "" || remoteCommit != commit {
		return fmt.Errorf("refusing to publish: remote tag %s must resolve to HEAD and be pushed before publishing", tag)
	}
	return nil
}

func validateVersion(version string) error {
	if strings.TrimSpace(version) == "" {
		return errors.New("version is required")
	}
	if version != strings.TrimSpace(version) {
		return errors.New("version must not contain leading or trailing whitespace")
	}
	if !strings.HasPrefix(version, "v") {
		return errors.New("version must start with \"v\" (for example v1.2.3)")
	}
	rest := version[1:]
	if rest == "" {
		return errors.New("version must include a value after \"v\"")
	}
	for _, r := range rest {
		switch {
		case r >= 'a' && r <= 'z':
		case r >= 'A' && r <= 'Z':
		case r >= '0' && r <= '9':
		case r == '.' || r == '-' || r == '+' || r == '_':
		default:
			return fmt.Errorf("version contains an unsupported character: %q", r)
		}
	}
	return nil
}

func findRepoRoot(start string) (string, error) {
	dir, err := filepath.Abs(start)
	if err != nil {
		return "", err
	}
	if start == "" {
		dir, err = os.Getwd()
		if err != nil {
			return "", err
		}
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir, nil
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", fmt.Errorf("go.mod not found above %s", start)
		}
		dir = parent
	}
}

func readNotes(path string) (string, error) {
	if path == "" {
		return "", nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return "", fmt.Errorf("read notes: %w", err)
	}
	return string(data), nil
}

func buildBinary(root, version, exePath string) error {
	commit := gitShortCommit(root)
	date := time.Now().UTC().Format(time.RFC3339)
	ldflags := fmt.Sprintf("-s -w -X main.buildVersion=%s -X main.buildCommit=%s -X main.buildDate=%s -X github.com/nemuio-o/createcode/internal/buildinfo.Version=%s", version, commit, date, version)
	cmd := exec.Command("go", "build", "-trimpath", "-ldflags", ldflags, "-o", exePath, "./cmd/createcode")
	cmd.Dir = root
	cmd.Env = append(os.Environ(), "GOOS=windows", "GOARCH=amd64", "CGO_ENABLED=0")
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	return cmd.Run()
}

func buildServerBinary(root, version, exePath string) error {
	ldflags := fmt.Sprintf("-s -w -X github.com/nemuio-o/createcode/internal/buildinfo.Version=%s", version)
	cmd := exec.Command("go", "build", "-trimpath", "-ldflags", ldflags, "-o", exePath, "./cmd/createcode-server")
	cmd.Dir = root
	cmd.Env = append(os.Environ(), "GOOS=windows", "GOARCH=amd64", "CGO_ENABLED=0")
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	return cmd.Run()
}

func gitShortCommit(root string) string {
	cmd := exec.Command("git", "rev-parse", "--short", "HEAD")
	cmd.Dir = root
	out, err := cmd.Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

type zipEntry struct {
	path string
	name string
	mode os.FileMode
}

func createZip(zipPath string, entries []zipEntry) error {
	f, err := os.Create(zipPath)
	if err != nil {
		return err
	}
	defer f.Close()

	zw := zip.NewWriter(f)
	for _, entry := range entries {
		src, err := os.Open(entry.path)
		if err != nil {
			zw.Close()
			return err
		}
		info, err := src.Stat()
		if err != nil {
			src.Close()
			zw.Close()
			return err
		}
		header := &zip.FileHeader{Name: entry.name, Method: zip.Deflate}
		header.SetMode(entry.mode)
		header.Modified = info.ModTime().UTC()
		dst, err := zw.CreateHeader(header)
		if err != nil {
			src.Close()
			zw.Close()
			return err
		}
		if _, err := io.Copy(dst, src); err != nil {
			src.Close()
			zw.Close()
			return err
		}
		if err := src.Close(); err != nil {
			zw.Close()
			return err
		}
	}
	return zw.Close()
}

func verifyArtifact(zipPath string, manifest update.Manifest, exeName, exePath string) error {
	zipHash, err := fileSHA256(zipPath)
	if err != nil {
		return err
	}
	if !strings.EqualFold(zipHash, manifest.Sha256) {
		return fmt.Errorf("zip sha256 mismatch: got %s, manifest has %s", zipHash, manifest.Sha256)
	}

	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		return err
	}
	defer zr.Close()

	found := false
	for _, f := range zr.File {
		if f.Name != exeName {
			continue
		}
		found = true
		rc, err := f.Open()
		if err != nil {
			return err
		}
		h := sha256.New()
		_, copyErr := io.Copy(h, rc)
		closeErr := rc.Close()
		if copyErr != nil {
			return copyErr
		}
		if closeErr != nil {
			return closeErr
		}
		exeHash, err := fileSHA256(exePath)
		if err != nil {
			return err
		}
		if got := hex.EncodeToString(h.Sum(nil)); !strings.EqualFold(got, exeHash) {
			return fmt.Errorf("zip entry %s does not match %s", exeName, exePath)
		}
	}
	if !found {
		return fmt.Errorf("zip does not contain %s", exeName)
	}
	return nil
}

func fileSHA256(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func runCommand(name string, args ...string) error {
	cmd := exec.Command(name, args...)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	return cmd.Run()
}
