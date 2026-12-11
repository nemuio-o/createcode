package update

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

const (
	// DefaultRepo is where release artifacts are published.
	DefaultRepo = "nemuio-o/createcode"

	maxArtifactBytes = 512 << 20
	maxBinaryBytes   = 256 << 20

	webDirName  = "web"
	webNewName  = "web.new"
	maxWebFiles = 2000
	maxWebBytes = 64 << 20
)

// InstallOptions describes one update install.
type InstallOptions struct {
	Manifest       Manifest
	Dir            string
	CurrentVersion string
	Force          bool
	HTTPClient     *http.Client
	Executable     func() (string, error)
	Now            func() time.Time
}

// InstalledFile is one binary replaced by Install.
type InstalledFile struct {
	Name   string `json:"name"`
	Path   string `json:"path"`
	Backup string `json:"backup,omitempty"`
}

// InstallResult reports what Install changed.
type InstallResult struct {
	Version         string          `json:"version"`
	Dir             string          `json:"dir"`
	Files           []InstalledFile `json:"files"`
	RestartRequired bool            `json:"restartRequired"`
}

type pendingBinary struct {
	name string
	temp string
}

type archiveKind int

const (
	archiveZip archiveKind = iota
	archiveTarGz
)

// Install downloads the release archive described by Manifest, verifies its
// SHA-256, and atomically replaces the CreateCode binaries in Dir. The running
// executable is renamed aside first, which Windows permits even while it is
// running; the backup is removed on a later launch.
//
// After the binaries are replaced, if a web directory exists next to them and
// the archive contains a web tree, the archive's tree replaces it atomically.
// The existing directory is renamed to web.old-<timestamp> and the staged
// web.new directory takes its place; leftovers are removed on the next launch
// by CleanupOldBinaries. Archives without a web tree leave the existing
// directory untouched.
func Install(ctx context.Context, opts InstallOptions) (InstallResult, error) {
	manifest := opts.Manifest
	manifest.Version = strings.TrimSpace(manifest.Version)
	if manifest.Version == "" {
		return InstallResult{}, errors.New("update manifest has no version")
	}
	if strings.TrimSpace(manifest.URL) == "" {
		return InstallResult{}, errors.New("update manifest has no download URL")
	}
	if strings.TrimSpace(manifest.Sha256) == "" {
		return InstallResult{}, errors.New("update manifest has no sha256; refusing to install an unverified archive")
	}
	if err := validateDownloadURL(manifest.URL); err != nil {
		return InstallResult{}, err
	}
	if opts.CurrentVersion != "" && !opts.Force {
		newer, err := IsNewer(opts.CurrentVersion, manifest.Version)
		if err == nil && !newer {
			return InstallResult{}, fmt.Errorf("v%s is not newer than the current version %s", manifest.Version, opts.CurrentVersion)
		}
	}
	kind, suffix, err := archiveFormat(manifest.URL)
	if err != nil {
		return InstallResult{}, err
	}

	dir := strings.TrimSpace(opts.Dir)
	if dir == "" {
		exe, err := executablePath(opts)
		if err != nil {
			return InstallResult{}, err
		}
		dir = filepath.Dir(exe)
	}
	dir, err = filepath.Abs(dir)
	if err != nil {
		return InstallResult{}, err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return InstallResult{}, fmt.Errorf("create install directory: %w", err)
	}
	cleanupOldBinaries(dir)

	archive, err := downloadArtifact(ctx, manifest, opts.HTTPClient, suffix)
	if err != nil {
		return InstallResult{}, err
	}
	defer os.Remove(archive)

	webDir := filepath.Join(dir, webDirName)
	replaceWeb := isDirectory(webDir)
	pending, webNew, err := extractArchive(archive, kind, dir, replaceWeb)
	if err != nil {
		return InstallResult{}, err
	}
	if webNew != "" {
		defer os.RemoveAll(webNew)
	}
	defer func() {
		for _, item := range pending {
			_ = os.Remove(item.temp)
		}
	}()

	hasCLI := false
	for _, item := range pending {
		if item.name == "createcode" || item.name == "createcode.exe" {
			hasCLI = true
		}
	}
	if !hasCLI {
		return InstallResult{}, errors.New("release archive does not contain a CreateCode executable")
	}

	running, _ := executablePath(opts)
	now := time.Now
	if opts.Now != nil {
		now = opts.Now
	}
	backupSuffix := ".old-" + now().UTC().Format("20060102T150405.000000000")
	result := InstallResult{Version: manifest.Version, Dir: dir}
	// Swap web/ first: renaming a directory fails on Windows while a running
	// `serve --web` holds files open, and failing here leaves both the UI and
	// the binaries on the old version instead of pairing new binaries with
	// the old UI.
	if webNew != "" {
		if err := installWebAssets(webNew, webDir, backupSuffix); err != nil {
			return result, fmt.Errorf("%w (stop any running `createcode serve --web` and retry)", err)
		}
	}
	for _, item := range pending {
		target := filepath.Join(dir, item.name)
		backup, restart, err := installFile(item.temp, target, running, backupSuffix)
		if err != nil {
			return result, err
		}
		result.Files = append(result.Files, InstalledFile{Name: item.name, Path: target, Backup: backup})
		if restart {
			result.RestartRequired = true
		}
	}
	cleanupOldBinaries(dir)
	return result, nil
}

func executablePath(opts InstallOptions) (string, error) {
	if opts.Executable != nil {
		return opts.Executable()
	}
	exe, err := os.Executable()
	if err != nil {
		return "", fmt.Errorf("locate the running executable: %w", err)
	}
	if resolved, err := filepath.EvalSymlinks(exe); err == nil {
		exe = resolved
	}
	return exe, nil
}

func archiveFormat(rawURL string) (archiveKind, string, error) {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return 0, "", fmt.Errorf("invalid update URL: %w", err)
	}
	lower := strings.ToLower(u.Path)
	switch {
	case strings.HasSuffix(lower, ".tar.gz"):
		return archiveTarGz, ".tar.gz", nil
	case strings.HasSuffix(lower, ".tgz"):
		return archiveTarGz, ".tgz", nil
	case strings.HasSuffix(lower, ".zip"):
		return archiveZip, ".zip", nil
	default:
		return 0, "", fmt.Errorf("unsupported update archive format: %s", rawURL)
	}
}

func downloadArtifact(ctx context.Context, manifest Manifest, client *http.Client, suffix string) (string, error) {
	if client == nil {
		client = &http.Client{Timeout: 10 * time.Minute}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, manifest.URL, nil)
	if err != nil {
		return "", fmt.Errorf("download update: %w", err)
	}
	req.Header.Set("User-Agent", "createcode-updater/"+manifest.Version)
	resp, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf("download update: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("download update: %s", resp.Status)
	}
	if resp.ContentLength > maxArtifactBytes {
		return "", fmt.Errorf("update archive is too large (%d bytes)", resp.ContentLength)
	}

	f, err := os.CreateTemp("", "createcode-update-*"+suffix)
	if err != nil {
		return "", fmt.Errorf("create update archive: %w", err)
	}
	name := f.Name()
	defer func() {
		if f != nil {
			f.Close()
		}
	}()
	hash := sha256.New()
	written, err := io.Copy(io.MultiWriter(f, hash), io.LimitReader(resp.Body, maxArtifactBytes+1))
	if err != nil {
		os.Remove(name)
		return "", fmt.Errorf("download update: %w", err)
	}
	if written > maxArtifactBytes {
		os.Remove(name)
		return "", fmt.Errorf("update archive exceeds %d bytes", maxArtifactBytes)
	}
	if err := f.Close(); err != nil {
		os.Remove(name)
		return "", fmt.Errorf("write update archive: %w", err)
	}
	f = nil
	got := hex.EncodeToString(hash.Sum(nil))
	if !strings.EqualFold(got, strings.TrimSpace(manifest.Sha256)) {
		os.Remove(name)
		return "", fmt.Errorf("update archive sha256 mismatch: got %s, expected %s", got, manifest.Sha256)
	}
	return name, nil
}

func extractArchive(archive string, kind archiveKind, dir string, replaceWeb bool) (pending []pendingBinary, webNew string, err error) {
	switch kind {
	case archiveZip:
		return extractZip(archive, dir, replaceWeb)
	case archiveTarGz:
		return extractTarGz(archive, dir, replaceWeb)
	default:
		return nil, "", errors.New("unsupported update archive format")
	}
}

func extractZip(archive, dir string, replaceWeb bool) (pending []pendingBinary, webNew string, err error) {
	zr, err := zip.OpenReader(archive)
	if err != nil {
		return nil, "", fmt.Errorf("open update archive: %w", err)
	}
	defer zr.Close()

	success := false
	defer func() {
		if success {
			return
		}
		for _, item := range pending {
			_ = os.Remove(item.temp)
		}
		if webNew != "" {
			_ = os.RemoveAll(webNew)
		}
	}()

	chosen := map[string]*zip.File{}
	var webFiles []*zip.File
	webSeen := false
	var total uint64
	for _, f := range zr.File {
		parts, err := safeArchiveParts(f.Name)
		if err != nil {
			return nil, "", err
		}
		if len(parts) == 0 {
			continue
		}
		mode := f.Mode()
		if mode&os.ModeSymlink != 0 {
			return nil, "", fmt.Errorf("update archive contains a symlink: %s", f.Name)
		}
		if f.FileInfo().IsDir() {
			if isWebRoot(parts) {
				webSeen = true
			}
			continue
		}
		if !mode.IsRegular() {
			return nil, "", fmt.Errorf("update archive contains an unsupported entry: %s", f.Name)
		}
		total += f.UncompressedSize64
		if total > maxArtifactBytes {
			return nil, "", fmt.Errorf("update archive exceeds %d bytes uncompressed", maxArtifactBytes)
		}
		if isWebPath(parts) {
			webSeen = true
			if replaceWeb {
				webFiles = append(webFiles, f)
			}
			continue
		}
		name, ok := binaryTarget(parts[len(parts)-1])
		if !ok {
			continue
		}
		if f.UncompressedSize64 > maxBinaryBytes {
			return nil, "", fmt.Errorf("update entry %s is too large", f.Name)
		}
		previous, exists := chosen[name]
		if !exists || preferEntry(f.Name, previous.Name) {
			chosen[name] = f
		}
	}
	if len(chosen) == 0 {
		return nil, "", errors.New("update archive contains no CreateCode binaries")
	}

	pending = make([]pendingBinary, 0, len(chosen))
	for name, f := range chosen {
		rc, err := f.Open()
		if err != nil {
			return nil, "", fmt.Errorf("read update entry %s: %w", f.Name, err)
		}
		tmp, err := os.CreateTemp(dir, ".createcode-update-*")
		if err != nil {
			rc.Close()
			return nil, "", fmt.Errorf("stage update entry %s: %w", f.Name, err)
		}
		written, copyErr := io.Copy(tmp, io.LimitReader(rc, maxBinaryBytes+1))
		closeErr := rc.Close()
		if copyErr != nil {
			tmp.Close()
			os.Remove(tmp.Name())
			return nil, "", fmt.Errorf("read update entry %s: %w", f.Name, copyErr)
		}
		if closeErr != nil {
			tmp.Close()
			os.Remove(tmp.Name())
			return nil, "", fmt.Errorf("read update entry %s: %w", f.Name, closeErr)
		}
		if written > maxBinaryBytes {
			tmp.Close()
			os.Remove(tmp.Name())
			return nil, "", fmt.Errorf("update entry %s is too large", f.Name)
		}
		if runtime.GOOS != "windows" {
			if err := tmp.Chmod(0o755); err != nil {
				tmp.Close()
				os.Remove(tmp.Name())
				return nil, "", fmt.Errorf("set mode on %s: %w", f.Name, err)
			}
		}
		if err := tmp.Close(); err != nil {
			os.Remove(tmp.Name())
			return nil, "", fmt.Errorf("stage update entry %s: %w", f.Name, err)
		}
		pending = append(pending, pendingBinary{name: name, temp: tmp.Name()})
	}

	if webSeen && replaceWeb {
		webNew = filepath.Join(dir, webNewName)
		_ = os.RemoveAll(webNew)
		if err := os.MkdirAll(webNew, 0o755); err != nil {
			return nil, "", fmt.Errorf("stage web assets: %w", err)
		}
		if err := extractZipWeb(webNew, webFiles); err != nil {
			return nil, "", err
		}
		if err := validateWebDir(webNew); err != nil {
			return nil, "", err
		}
	}
	success = true
	return pending, webNew, nil
}

func extractZipWeb(root string, files []*zip.File) error {
	count := 0
	var total int64
	for _, f := range files {
		parts, err := safeArchiveParts(f.Name)
		if err != nil {
			return err
		}
		if len(parts) == 0 {
			continue
		}
		rel, ok := webRel(parts)
		if !ok || rel == "" {
			continue
		}
		count++
		if count > maxWebFiles {
			return fmt.Errorf("web archive contains more than %d files", maxWebFiles)
		}
		if f.UncompressedSize64 > maxWebBytes {
			return fmt.Errorf("web entry %s is too large", f.Name)
		}
		rc, err := f.Open()
		if err != nil {
			return fmt.Errorf("read web entry %s: %w", f.Name, err)
		}
		written, copyErr := writeWebFile(root, rel, rc, &total)
		closeErr := rc.Close()
		if copyErr != nil {
			return fmt.Errorf("read web entry %s: %w", f.Name, copyErr)
		}
		if closeErr != nil {
			return fmt.Errorf("read web entry %s: %w", f.Name, closeErr)
		}
		if uint64(written) != f.UncompressedSize64 {
			return fmt.Errorf("web entry %s has an unexpected size", f.Name)
		}
	}
	return nil
}

func extractTarGz(archive, dir string, replaceWeb bool) (pending []pendingBinary, webNew string, err error) {
	f, err := os.Open(archive)
	if err != nil {
		return nil, "", fmt.Errorf("open update archive: %w", err)
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return nil, "", fmt.Errorf("open update archive: %w", err)
	}
	defer gz.Close()
	tr := tar.NewReader(gz)

	type candidate struct {
		source string
		temp   string
	}
	chosen := map[string]*candidate{}

	success := false
	defer func() {
		if success {
			return
		}
		for _, c := range chosen {
			_ = os.Remove(c.temp)
		}
		if webNew != "" {
			_ = os.RemoveAll(webNew)
		}
	}()

	webSeen := false
	webCount := 0
	var webTotal int64
	var total uint64
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, "", fmt.Errorf("read update archive: %w", err)
		}
		parts, err := safeArchiveParts(hdr.Name)
		if err != nil {
			return nil, "", err
		}
		if len(parts) == 0 {
			continue
		}
		switch hdr.Typeflag {
		case tar.TypeDir:
			if isWebRoot(parts) {
				webSeen = true
			}
			continue
		case tar.TypeReg, tar.TypeRegA:
		default:
			return nil, "", fmt.Errorf("update archive contains an unsupported entry: %s", hdr.Name)
		}
		if hdr.Size < 0 {
			return nil, "", fmt.Errorf("update entry %s has an invalid size", hdr.Name)
		}
		total += uint64(hdr.Size)
		if total > maxArtifactBytes {
			return nil, "", fmt.Errorf("update archive exceeds %d bytes uncompressed", maxArtifactBytes)
		}

		if isWebPath(parts) {
			webSeen = true
			if !replaceWeb {
				continue
			}
			rel, ok := webRel(parts)
			if !ok || rel == "" {
				continue
			}
			if hdr.Size > maxWebBytes {
				return nil, "", fmt.Errorf("web entry %s is too large", hdr.Name)
			}
			webCount++
			if webCount > maxWebFiles {
				return nil, "", fmt.Errorf("web archive contains more than %d files", maxWebFiles)
			}
			if webNew == "" {
				webNew = filepath.Join(dir, webNewName)
				_ = os.RemoveAll(webNew)
				if err := os.MkdirAll(webNew, 0o755); err != nil {
					return nil, "", fmt.Errorf("stage web assets: %w", err)
				}
			}
			written, err := writeWebFile(webNew, rel, tr, &webTotal)
			if err != nil {
				return nil, "", fmt.Errorf("read web entry %s: %w", hdr.Name, err)
			}
			if written != hdr.Size {
				return nil, "", fmt.Errorf("web entry %s has an unexpected size", hdr.Name)
			}
			continue
		}

		name, ok := binaryTarget(parts[len(parts)-1])
		if !ok {
			continue
		}
		if hdr.Size > maxBinaryBytes {
			return nil, "", fmt.Errorf("update entry %s is too large", hdr.Name)
		}
		tmp, err := os.CreateTemp(dir, ".createcode-update-*")
		if err != nil {
			return nil, "", fmt.Errorf("stage update entry %s: %w", hdr.Name, err)
		}
		written, copyErr := io.Copy(tmp, io.LimitReader(tr, maxBinaryBytes+1))
		if copyErr != nil {
			tmp.Close()
			os.Remove(tmp.Name())
			return nil, "", fmt.Errorf("read update entry %s: %w", hdr.Name, copyErr)
		}
		if written > maxBinaryBytes {
			tmp.Close()
			os.Remove(tmp.Name())
			return nil, "", fmt.Errorf("update entry %s is too large", hdr.Name)
		}
		if written != hdr.Size {
			tmp.Close()
			os.Remove(tmp.Name())
			return nil, "", fmt.Errorf("update entry %s has an unexpected size", hdr.Name)
		}
		if runtime.GOOS != "windows" {
			if err := tmp.Chmod(0o755); err != nil {
				tmp.Close()
				os.Remove(tmp.Name())
				return nil, "", fmt.Errorf("set mode on %s: %w", hdr.Name, err)
			}
		}
		if err := tmp.Close(); err != nil {
			os.Remove(tmp.Name())
			return nil, "", fmt.Errorf("stage update entry %s: %w", hdr.Name, err)
		}
		source := strings.Join(parts, "/")
		if previous, exists := chosen[name]; exists {
			if preferEntry(source, previous.source) {
				_ = os.Remove(previous.temp)
				chosen[name] = &candidate{source: source, temp: tmp.Name()}
			} else {
				_ = os.Remove(tmp.Name())
			}
		} else {
			chosen[name] = &candidate{source: source, temp: tmp.Name()}
		}
	}
	if len(chosen) == 0 {
		return nil, "", errors.New("update archive contains no CreateCode binaries")
	}
	if webSeen && replaceWeb && webNew == "" {
		webNew = filepath.Join(dir, webNewName)
		_ = os.RemoveAll(webNew)
		if err := os.MkdirAll(webNew, 0o755); err != nil {
			return nil, "", fmt.Errorf("stage web assets: %w", err)
		}
	}
	if webNew != "" {
		if err := validateWebDir(webNew); err != nil {
			return nil, "", err
		}
	}
	pending = make([]pendingBinary, 0, len(chosen))
	for name, c := range chosen {
		pending = append(pending, pendingBinary{name: name, temp: c.temp})
	}
	success = true
	return pending, webNew, nil
}

func writeWebFile(root, rel string, r io.Reader, total *int64) (int64, error) {
	dst := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return 0, err
	}
	f, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return 0, err
	}
	remaining := int64(maxWebBytes) - *total
	if remaining <= 0 {
		f.Close()
		return 0, fmt.Errorf("web assets exceed %d bytes", maxWebBytes)
	}
	written, copyErr := io.Copy(f, io.LimitReader(r, remaining+1))
	closeErr := f.Close()
	if copyErr != nil {
		os.Remove(dst)
		return 0, copyErr
	}
	if closeErr != nil {
		os.Remove(dst)
		return 0, closeErr
	}
	if written > remaining {
		os.Remove(dst)
		return 0, fmt.Errorf("web assets exceed %d bytes", maxWebBytes)
	}
	*total += written
	return written, nil
}

func validateWebDir(root string) error {
	info, err := os.Lstat(filepath.Join(root, "index.html"))
	if err != nil {
		return fmt.Errorf("web assets are missing index.html: %w", err)
	}
	if !info.Mode().IsRegular() {
		return errors.New("web assets index.html is not a regular file")
	}
	return nil
}

func installWebAssets(newDir, webDir, suffix string) error {
	if err := validateWebDir(newDir); err != nil {
		return err
	}
	backup := ""
	if info, err := os.Lstat(webDir); err == nil {
		if !info.IsDir() {
			return fmt.Errorf("web path %s is not a directory", webDir)
		}
		backup = webDir + suffix
		if _, err := os.Lstat(backup); err == nil {
			_ = os.RemoveAll(backup)
		}
		if err := os.Rename(webDir, backup); err != nil {
			return fmt.Errorf("move existing web assets aside: %w", err)
		}
	} else if !os.IsNotExist(err) {
		return fmt.Errorf("inspect web assets: %w", err)
	}
	if err := os.Rename(newDir, webDir); err != nil {
		if backup != "" {
			_ = os.Rename(backup, webDir)
		}
		return fmt.Errorf("install web assets: %w", err)
	}
	if backup != "" {
		// The old tree can still be in use on Windows; leave it for the next
		// launch when removing it here fails.
		_ = os.RemoveAll(backup)
	}
	return nil
}

func isDirectory(path string) bool {
	info, err := os.Lstat(path)
	return err == nil && info.IsDir()
}

func isWebRoot(parts []string) bool {
	return len(parts) >= 1 && strings.EqualFold(parts[0], webDirName)
}

func isWebPath(parts []string) bool {
	return len(parts) >= 2 && strings.EqualFold(parts[0], webDirName)
}

func webRel(parts []string) (string, bool) {
	if !isWebPath(parts) {
		return "", false
	}
	return strings.Join(parts[1:], "/"), true
}

// safeArchiveParts validates an archive entry name and returns its cleaned
// path components. Absolute paths, parent references and Windows-specific
// path syntax are rejected so extracted web assets cannot escape their root.
func safeArchiveParts(name string) ([]string, error) {
	raw := strings.ReplaceAll(name, "\\", "/")
	if raw == "" {
		return nil, errors.New("update archive contains an empty path")
	}
	if strings.HasPrefix(raw, "/") || hasDrivePrefix(raw) {
		return nil, fmt.Errorf("update archive contains an absolute path: %s", name)
	}
	parts := make([]string, 0, 4)
	for _, part := range strings.Split(raw, "/") {
		if part == "" || part == "." {
			continue
		}
		if part == ".." {
			return nil, fmt.Errorf("update archive contains a parent path: %s", name)
		}
		if strings.ContainsAny(part, ":\x00") {
			return nil, fmt.Errorf("update archive contains an invalid path: %s", name)
		}
		parts = append(parts, part)
	}
	if len(parts) == 0 {
		// A bare "." or "./" entry describes the archive root and is harmless.
		return nil, nil
	}
	return parts, nil
}

func hasDrivePrefix(name string) bool {
	return len(name) >= 2 && name[1] == ':' &&
		((name[0] >= 'a' && name[0] <= 'z') || (name[0] >= 'A' && name[0] <= 'Z'))
}

func binaryTarget(base string) (string, bool) {
	lower := strings.ToLower(base)
	if !strings.HasPrefix(lower, "createcode") {
		return "", false
	}
	if runtime.GOOS != "windows" && hasFileExtension(lower) {
		// A Unix binary has no extension; ".exe", ".md", ".sha256" and the
		// like are other platforms' builds or release metadata. Version dots
		// ("createcode_0.0.4_linux_amd64") are not extensions.
		return "", false
	}
	if strings.Contains(lower, "desktop") {
		if runtime.GOOS == "windows" {
			return "createcode-desktop.exe", true
		}
		return "createcode-desktop", true
	}
	if strings.Contains(lower, "server") {
		if runtime.GOOS == "windows" {
			return "createcode-server.exe", true
		}
		return "createcode-server", true
	}
	if runtime.GOOS == "windows" {
		if !strings.HasSuffix(lower, ".exe") {
			return "", false
		}
		if lower == "createcode.exe" {
			return "createcode.exe", true
		}
		if strings.HasPrefix(lower, "createcode_") && (matchesPlatform(lower, "windows") || !hasPlatformToken(lower)) {
			return "createcode.exe", true
		}
		return "", false
	}
	if lower == "createcode" {
		return "createcode", true
	}
	if strings.HasPrefix(lower, "createcode_") && (!hasPlatformToken(lower) || matchesPlatform(lower, runtime.GOOS)) {
		return "createcode", true
	}
	return "", false
}

// hasFileExtension reports whether name ends in an extension such as ".exe"
// or ".md". An extension starts with a letter, so the numeric tail of a
// version ("_0.0.4" or "_0.0.4_linux_amd64") does not count.
func hasFileExtension(name string) bool {
	ext := filepath.Ext(name)
	if len(ext) < 2 {
		return false
	}
	c := ext[1]
	return c >= 'a' && c <= 'z'
}

func hasPlatformToken(name string) bool {
	for _, osName := range []string{"windows", "linux", "darwin"} {
		if strings.Contains(name, "_"+osName+"_") || strings.Contains(name, "-"+osName+"-") {
			return true
		}
	}
	return false
}

func matchesPlatform(name, goos string) bool {
	return strings.Contains(name, "_"+goos+"_") || strings.Contains(name, "-"+goos+"-")
}

func preferEntry(candidate, current string) bool {
	candidateBase := strings.ToLower(filepath.Base(candidate))
	currentBase := strings.ToLower(filepath.Base(current))
	exact := "createcode"
	if runtime.GOOS == "windows" {
		exact += ".exe"
	}
	return candidateBase == exact && currentBase != exact
}

func installFile(temp, target, running, suffix string) (backup string, restart bool, err error) {
	info, statErr := os.Stat(target)
	exists := statErr == nil
	if statErr != nil && !os.IsNotExist(statErr) {
		return "", false, fmt.Errorf("inspect %s: %w", target, statErr)
	}
	running = strings.TrimSpace(running)
	same := false
	if running != "" {
		same = strings.EqualFold(filepath.Clean(target), filepath.Clean(running))
	}
	if exists {
		backup = target + suffix
		if err := os.Rename(target, backup); err != nil {
			if same {
				return "", false, fmt.Errorf("cannot replace the running executable %s: close it and try again: %w", target, err)
			}
			return "", false, fmt.Errorf("move %s aside: %w", target, err)
		}
	}
	if err := os.Rename(temp, target); err != nil {
		if backup != "" {
			_ = os.Rename(backup, target)
		}
		return "", false, fmt.Errorf("install %s: %w", target, err)
	}
	if runtime.GOOS != "windows" {
		if info != nil {
			_ = os.Chmod(target, info.Mode().Perm()|0o111)
		} else {
			_ = os.Chmod(target, 0o755)
		}
	}
	restart = same
	if backup != "" && !restart {
		if err := os.Remove(backup); err == nil {
			backup = ""
		}
	}
	return backup, restart, nil
}

// CleanupOldBinaries removes inactive executables and web trees left by a
// previous update. It is safe to call at startup and after an install.
func CleanupOldBinaries(dir string) {
	if strings.TrimSpace(dir) == "" {
		if exe, err := os.Executable(); err == nil {
			dir = filepath.Dir(exe)
		}
	}
	if dir == "" {
		return
	}
	cleanupOldBinaries(dir)
}

func cleanupOldBinaries(dir string) {
	for _, pattern := range []string{"createcode*.old-*", "web.old-*"} {
		matches, err := filepath.Glob(filepath.Join(dir, pattern))
		if err != nil {
			continue
		}
		for _, path := range matches {
			_ = os.RemoveAll(path)
		}
	}
	_ = os.RemoveAll(filepath.Join(dir, webNewName))
	staged, err := filepath.Glob(filepath.Join(dir, ".createcode-update-*"))
	if err != nil {
		return
	}
	for _, path := range staged {
		_ = os.RemoveAll(path)
	}
}

func validateDownloadURL(raw string) error {
	u, err := url.Parse(raw)
	if err != nil {
		return fmt.Errorf("invalid update URL: %w", err)
	}
	if u.Scheme == "https" {
		return nil
	}
	if u.Scheme == "http" && isLoopback(u.Hostname()) {
		return nil
	}
	return fmt.Errorf("update URL must use https (http is allowed only for loopback): %s", raw)
}

func isLoopback(host string) bool {
	host = strings.TrimSpace(strings.ToLower(host))
	if host == "localhost" {
		return true
	}
	if ip := strings.Trim(host, "[]"); ip != "" {
		if ip == "::1" || strings.HasPrefix(ip, "127.") {
			return true
		}
	}
	return false
}

func parseChecksum(text string) (string, error) {
	fields := strings.Fields(text)
	if len(fields) == 0 {
		return "", errors.New("checksum file is empty")
	}
	value := strings.ToLower(fields[0])
	if len(value) != 64 {
		return "", fmt.Errorf("invalid sha256 checksum %q", value)
	}
	if _, err := hex.DecodeString(value); err != nil {
		return "", fmt.Errorf("invalid sha256 checksum %q", value)
	}
	return value, nil
}
