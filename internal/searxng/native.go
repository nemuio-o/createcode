package searxng

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	uvVersion       = "0.13.15"
	searxngCommit   = "24d2ed53d4df3d2693700beae5c2db3a610e67e3"
	nativeVersion   = searxngCommit
	nativeTarSHA256 = "78d5db70b14fd811389e302d9efec858884054aa0ba7f04d81390709b17c6931"

	uvDownloadLimit     = 120 << 20
	sourceDownloadLimit = 60 << 20
	tarDecompressLimit  = 300 << 20

	childStopTimeout = 5 * time.Second
)

var errDownloadMismatch = errors.New("the downloaded file is not the expected one")
var errStoppedEarly = errors.New("SearXNG stopped while starting")

type uvTarget struct {
	archive string
	sha256  string
}

var uvTargets = map[string]uvTarget{
	"windows/amd64": {"uv-x86_64-pc-windows-msvc.zip", "acd56d3aa1f34368c52f7f5d3230abdf3e17f43247c396c0096821f5219b5c6c"},
	"windows/arm64": {"uv-aarch64-pc-windows-msvc.zip", "3992b7145b046670430ef0b7797c6df30072f934c944cc3cd0ef67630eef2055"},
	"darwin/arm64":  {"uv-aarch64-apple-darwin.tar.gz", "fd5de59c5e2bb987ee79ecfc4176973a0ad0befa8a8833e2dbf09a17678a6c21"},
	"darwin/amd64":  {"uv-x86_64-apple-darwin.tar.gz", "75e3ab5a3697d6dcc63c1a164d22e1737b7f3d14f81ee0a139eae6727f95def5"},
	"linux/amd64":   {"uv-x86_64-unknown-linux-gnu.tar.gz", "0bfe1e1319fcf977189b2cae1e39de6525f9412714a580b5c6d209d03e7dceab"},
	"linux/arm64":   {"uv-aarch64-unknown-linux-gnu.tar.gz", "9c7ffc5ef480251577f6388ef1c09b5d717a61df5b23bdbd03ebf63ee9102767"},
}

type nativeInstall struct {
	Version string `json:"version"`
	Port    int    `json:"port"`
}

func (m *Manager) initNative() {
	m.platform = runtime.GOOS + "/" + runtime.GOARCH
	m.uvBaseURL = "https://github.com/astral-sh/uv/releases/download/" + uvVersion + "/"
	m.sourceURL = "https://github.com/searxng/searxng/archive/" + searxngCommit + ".tar.gz"
	m.sourceSHA = nativeTarSHA256
	m.httpClient = &http.Client{}
	m.download = m.downloadFile
	m.uvRun = runUVCommand
	m.startProcess = startNativeProcess
	m.waitNative = waitNativeReady
}

// NewForPlatform returns a manager for an explicit GOOS/GOARCH target.
func NewForPlatform(dir, platform string) *Manager {
	m := New(dir)
	m.platform = platform
	return m
}

func (m *Manager) nativeSupported() bool {
	_, ok := uvTargets[m.platform]
	return ok
}

func (m *Manager) nativeDir() string {
	return filepath.Join(m.dir, "native")
}

func nativeBase(port int) string {
	return "http://127.0.0.1:" + strconv.Itoa(port)
}

func (m *Manager) readInstalled() (nativeInstall, bool) {
	data, err := os.ReadFile(filepath.Join(m.nativeDir(), "installed.json"))
	if err != nil {
		return nativeInstall{}, false
	}
	var inst nativeInstall
	if err := json.Unmarshal(data, &inst); err != nil {
		return nativeInstall{}, false
	}
	if inst.Port <= 0 || inst.Port > 65535 {
		return nativeInstall{}, false
	}
	return inst, true
}

func (m *Manager) writeInstalled(version string, port int) error {
	native := m.nativeDir()
	if err := mkdirPrivate(native); err != nil {
		return err
	}
	data, err := json.Marshal(nativeInstall{Version: version, Port: port})
	if err != nil {
		return err
	}
	path := filepath.Join(native, "installed.json")
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	if _, err := f.Write(data); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return os.Chmod(path, 0o600)
}

func (m *Manager) uvExeName() string {
	if strings.HasPrefix(m.platform, "windows/") {
		return "uv.exe"
	}
	return "uv"
}

func mkdirPrivate(dir string) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	return os.Chmod(dir, 0o700)
}

func writePrivateFile(path string, data []byte, mode os.FileMode) error {
	if err := os.WriteFile(path, data, mode); err != nil {
		return err
	}
	return os.Chmod(path, mode)
}

func removeAllRetry(path string, attempts int) error {
	var err error
	for i := 0; i < attempts; i++ {
		err = os.RemoveAll(path)
		if err == nil {
			return nil
		}
		time.Sleep(time.Duration(50*(i+1)) * time.Millisecond)
	}
	return err
}

func portFree(port int) bool {
	listener, err := net.Listen("tcp", "127.0.0.1:"+strconv.Itoa(port))
	if err != nil {
		return false
	}
	_ = listener.Close()
	return true
}

// Process management.

type processSpec struct {
	exe     string
	args    []string
	dir     string
	env     []string
	logPath string
}

type nativeProc interface {
	Wait() error
	SignalStop()
	Kill() error
}

type osProcess struct {
	cmd      *exec.Cmd
	stdin    *os.File
	log      *os.File
	closeIn  sync.Once
	closeLog sync.Once
	killOnce sync.Once
	killErr  error
}

func startNativeProcess(_ context.Context, spec processSpec) (nativeProc, error) {
	if err := mkdirPrivate(filepath.Dir(spec.logPath)); err != nil {
		return nil, err
	}
	log, err := os.OpenFile(spec.logPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return nil, err
	}
	_ = os.Chmod(spec.logPath, 0o600)
	r, w, err := os.Pipe()
	if err != nil {
		_ = log.Close()
		return nil, err
	}
	cmd := exec.Command(spec.exe, spec.args...)
	cmd.Dir = spec.dir
	cmd.Env = spec.env
	cmd.Stdin = r
	cmd.Stdout = io.Discard
	cmd.Stderr = log
	hideWindow(cmd)
	err = cmd.Start()
	_ = r.Close()
	if err != nil {
		_ = w.Close()
		_ = log.Close()
		return nil, err
	}
	return &osProcess{cmd: cmd, stdin: w, log: log}, nil
}

func (p *osProcess) SignalStop() {
	p.closeIn.Do(func() { _ = p.stdin.Close() })
}

func (p *osProcess) Kill() error {
	p.killOnce.Do(func() {
		if p.cmd.Process != nil {
			p.killErr = p.cmd.Process.Kill()
		}
	})
	return p.killErr
}

func (p *osProcess) Wait() error {
	err := p.cmd.Wait()
	p.closeIn.Do(func() { _ = p.stdin.Close() })
	p.closeLog.Do(func() { _ = p.log.Close() })
	return err
}

type nativeChild struct {
	proc    nativeProc
	done    chan struct{}
	stopMu  sync.Mutex
	waited  bool
	waitErr error
}

func newNativeChild(proc nativeProc) *nativeChild {
	c := &nativeChild{proc: proc, done: make(chan struct{})}
	go func() {
		err := proc.Wait()
		c.stopMu.Lock()
		c.waitErr = err
		c.waited = true
		c.stopMu.Unlock()
		close(c.done)
	}()
	return c
}

func (c *nativeChild) alive() bool {
	select {
	case <-c.done:
		return false
	default:
		return true
	}
}

func (c *nativeChild) stop(timeout time.Duration) {
	c.stopMu.Lock()
	already := c.waited
	c.stopMu.Unlock()
	if !already {
		c.proc.SignalStop()
	}
	select {
	case <-c.done:
		return
	case <-time.After(timeout):
	}
	_ = c.proc.Kill()
	<-c.done
}

func (m *Manager) stopChild(timeout time.Duration) {
	m.mu.Lock()
	child := m.child
	m.child = nil
	m.mu.Unlock()
	if child != nil {
		child.stop(timeout)
	}
}

func (m *Manager) launchNative(ctx context.Context, py string, port int) (*nativeChild, error) {
	m.stopChild(childStopTimeout)
	native := m.nativeDir()
	appDir := filepath.Join(native, "app")
	tmpDir := filepath.Join(appDir, "tmp")
	if err := mkdirPrivate(tmpDir); err != nil {
		return nil, fmt.Errorf("SearXNG's temporary directory could not be created: %w", err)
	}
	if err := m.writeNativeSettings(); err != nil {
		return nil, err
	}
	spec := processSpec{
		exe:     py,
		args:    []string{"-I", "app/run.py", "app", strconv.Itoa(port)},
		dir:     native,
		env:     searxngEnv(tmpDir, filepath.Join(appDir, "settings.yml")),
		logPath: filepath.Join(appDir, "searxng.log"),
	}
	m.mu.Lock()
	closed := m.closed
	m.mu.Unlock()
	if closed {
		return nil, errors.New("web search is shutting down")
	}
	proc, err := m.startProcess(ctx, spec)
	if err != nil {
		return nil, fmt.Errorf("SearXNG could not be started: %w", err)
	}
	child := newNativeChild(proc)
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		child.stop(childStopTimeout)
		return nil, errors.New("web search is shutting down")
	}
	m.child = child
	m.mu.Unlock()
	return child, nil
}

func (m *Manager) writeNativeSettings() error {
	return writeSettingsFile(filepath.Join(m.nativeDir(), "app", "settings.yml"), 0o700, 0o600)
}

// Close stops the native child, waiting up to five seconds before killing it.
// It is safe to call twice.
func (m *Manager) Close() {
	m.mu.Lock()
	m.closed = true
	m.mu.Unlock()
	m.stopChild(childStopTimeout)
}

// Environment allowlists.

var uvEnvNames = []string{
	"PATH", "SystemRoot", "SystemDrive", "HOME", "USERPROFILE",
	"TEMP", "TMP", "TMPDIR", "LOCALAPPDATA", "APPDATA",
	"HTTP_PROXY", "http_proxy", "HTTPS_PROXY", "https_proxy",
	"NO_PROXY", "no_proxy", "ALL_PROXY", "all_proxy",
	"SSL_CERT_FILE", "SSL_CERT_DIR",
}

var searxngEnvNames = []string{
	"SystemRoot", "SystemDrive",
	"HTTP_PROXY", "http_proxy", "HTTPS_PROXY", "https_proxy",
	"NO_PROXY", "no_proxy", "ALL_PROXY", "all_proxy",
	"SSL_CERT_FILE", "SSL_CERT_DIR",
}

func currentEnv() map[string][2]string {
	env := map[string][2]string{}
	for _, entry := range os.Environ() {
		key, value, ok := strings.Cut(entry, "=")
		if !ok {
			continue
		}
		if _, exists := env[key]; !exists {
			env[key] = [2]string{key, value}
		}
	}
	return env
}

func buildAllowlistEnv(names []string, prefixes []string, extra [][2]string) []string {
	current := currentEnv()
	matched := map[string][2]string{}
	for _, name := range names {
		if pair, ok := current[name]; ok {
			matched[pair[0]] = pair
			continue
		}
		if runtime.GOOS == "windows" {
			for key, pair := range current {
				if strings.EqualFold(key, name) {
					matched[pair[0]] = pair
					break
				}
			}
		}
	}
	for _, prefix := range prefixes {
		var keys []string
		for key := range current {
			if strings.HasPrefix(strings.ToUpper(key), prefix) {
				keys = append(keys, key)
			}
		}
		sort.Strings(keys)
		for _, key := range keys {
			matched[key] = current[key]
		}
	}
	out := make([]string, 0, len(matched)+len(extra))
	emitted := map[string]bool{}
	for _, name := range names {
		pair, ok := matched[name]
		if !ok && runtime.GOOS == "windows" {
			for key, candidate := range matched {
				if strings.EqualFold(key, name) {
					pair, ok = candidate, true
					break
				}
			}
		}
		if !ok || emitted[pair[0]] {
			continue
		}
		emitted[pair[0]] = true
		out = append(out, pair[0]+"="+pair[1])
	}
	for _, prefix := range prefixes {
		var keys []string
		for key := range matched {
			if strings.HasPrefix(strings.ToUpper(key), prefix) {
				keys = append(keys, key)
			}
		}
		sort.Strings(keys)
		for _, key := range keys {
			if emitted[key] {
				continue
			}
			emitted[key] = true
			pair := matched[key]
			out = append(out, pair[0]+"="+pair[1])
		}
	}
	for _, kv := range extra {
		out = append(out, kv[0]+"="+kv[1])
	}
	return out
}

func (m *Manager) uvEnv() []string {
	native := m.nativeDir()
	return buildAllowlistEnv(uvEnvNames, []string{"SSL_CERT_"}, [][2]string{
		{"UV_PYTHON_INSTALL_DIR", filepath.Join(native, "python")},
		{"UV_CACHE_DIR", filepath.Join(native, "cache")},
		{"UV_NO_CONFIG", "1"},
		{"UV_NO_PROGRESS", "1"},
	})
}

func searxngEnv(tmpDir, settingsPath string) []string {
	return buildAllowlistEnv(searxngEnvNames, []string{"SSL_CERT_"}, [][2]string{
		{"SEARXNG_SETTINGS_PATH", settingsPath},
		{"TEMP", tmpDir},
		{"TMP", tmpDir},
		{"TMPDIR", tmpDir},
		{"HOME", tmpDir},
		{"PYTHONUTF8", "1"},
	})
}

// Downloads and archives.

func (m *Manager) downloadFile(ctx context.Context, rawURL, dest string, maxBytes int64, expectedSHA string) error {
	return downloadToFile(ctx, m.httpClient, rawURL, dest, maxBytes, expectedSHA)
}

func downloadToFile(ctx context.Context, client *http.Client, rawURL, dest string, maxBytes int64, expectedSHA string) error {
	u, err := url.Parse(rawURL)
	if err != nil {
		return err
	}
	if !strings.EqualFold(u.Scheme, "https") {
		return errors.New("downloads must use https")
	}
	base := &http.Client{}
	if client != nil {
		*base = *client
	}
	base.Timeout = 0
	previous := base.CheckRedirect
	base.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if !strings.EqualFold(req.URL.Scheme, "https") {
			return errors.New("downloads must use https")
		}
		if len(via) >= 10 {
			return errors.New("too many redirects")
		}
		if previous != nil {
			return previous(req, via)
		}
		return nil
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return err
	}
	resp, err := base.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	if resp.ContentLength > maxBytes {
		return errors.New("the downloaded file is too large")
	}
	if err := os.MkdirAll(filepath.Dir(dest), 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(dest), ".download-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = tmp.Close()
			_ = os.Remove(tmpName)
		}
	}()
	hash := sha256.New()
	written, err := io.Copy(io.MultiWriter(tmp, hash), io.LimitReader(resp.Body, maxBytes+1))
	if err != nil {
		return err
	}
	if written > maxBytes {
		return errors.New("the downloaded file is too large")
	}
	if expectedSHA != "" {
		got := hex.EncodeToString(hash.Sum(nil))
		if !strings.EqualFold(got, strings.TrimSpace(expectedSHA)) {
			return errDownloadMismatch
		}
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Remove(dest); err != nil && !os.IsNotExist(err) {
		return err
	}
	if err := os.Rename(tmpName, dest); err != nil {
		return err
	}
	cleanup = false
	return nil
}

func writeExecutable(dest string, r io.Reader) error {
	if err := mkdirPrivate(filepath.Dir(dest)); err != nil {
		return err
	}
	f, err := os.OpenFile(dest, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o700)
	if err != nil {
		return err
	}
	if _, err := io.Copy(f, r); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return os.Chmod(dest, 0o700)
}

func extractUV(archive, dest string) error {
	if strings.HasSuffix(strings.ToLower(archive), ".zip") {
		return extractUVZip(archive, dest)
	}
	return extractUVTarGz(archive, dest)
}

func extractUVZip(archive, dest string) error {
	zr, err := zip.OpenReader(archive)
	if err != nil {
		return err
	}
	defer zr.Close()
	for _, f := range zr.File {
		if f.FileInfo().IsDir() || f.Mode()&os.ModeSymlink != 0 {
			continue
		}
		base := path.Base(strings.ReplaceAll(f.Name, "\\", "/"))
		if base != "uv" && base != "uv.exe" {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			return err
		}
		writeErr := writeExecutable(dest, rc)
		_ = rc.Close()
		if writeErr != nil {
			return writeErr
		}
		return nil
	}
	return errors.New("uv was not found in its archive")
}

func extractUVTarGz(archive, dest string) error {
	f, err := os.Open(archive)
	if err != nil {
		return err
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return err
	}
	defer gz.Close()
	tr := tar.NewReader(gz)
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
		if hdr.Typeflag != tar.TypeReg && hdr.Typeflag != tar.TypeRegA {
			continue
		}
		base := path.Base(strings.ReplaceAll(hdr.Name, "\\", "/"))
		if base != "uv" && base != "uv.exe" {
			continue
		}
		return writeExecutable(dest, tr)
	}
	return errors.New("uv was not found in its archive")
}

func decompressAndCheck(ctx context.Context, srcPath, destPath string, maxBytes int64, expectedSHA string) error {
	in, err := os.Open(srcPath)
	if err != nil {
		return err
	}
	defer in.Close()
	gz, err := gzip.NewReader(in)
	if err != nil {
		return err
	}
	defer gz.Close()
	out, err := os.OpenFile(destPath, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	ok := false
	defer func() {
		_ = out.Close()
		if !ok {
			_ = os.Remove(destPath)
		}
	}()
	hash := sha256.New()
	buf := make([]byte, 32*1024)
	var total int64
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		n, readErr := gz.Read(buf)
		if n > 0 {
			total += int64(n)
			if total > maxBytes {
				return errors.New("the downloaded file is too large")
			}
			if _, err := out.Write(buf[:n]); err != nil {
				return err
			}
			_, _ = hash.Write(buf[:n])
		}
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			return readErr
		}
	}
	if err := out.Close(); err != nil {
		return err
	}
	if expectedSHA != "" {
		got := hex.EncodeToString(hash.Sum(nil))
		if !strings.EqualFold(got, strings.TrimSpace(expectedSHA)) {
			return errDownloadMismatch
		}
	}
	ok = true
	return nil
}

func safeArchiveRel(name string) (string, error) {
	if strings.ContainsRune(name, 0) {
		return "", errors.New("archive contains an unsafe path")
	}
	clean := path.Clean(name)
	if clean == "." || clean == ".." || strings.HasPrefix(clean, "../") || path.IsAbs(clean) {
		return "", errors.New("archive contains an unsafe path")
	}
	if clean != name {
		return "", errors.New("archive contains an unsafe path")
	}
	if !filepath.IsLocal(filepath.FromSlash(clean)) {
		return "", errors.New("archive contains an unsafe path")
	}
	return clean, nil
}

func withinDir(base, target string) bool {
	rel, err := filepath.Rel(base, target)
	if err != nil {
		return false
	}
	return filepath.IsLocal(rel)
}

func extractSource(tarPath, appDir string) error {
	f, err := os.Open(tarPath)
	if err != nil {
		return err
	}
	defer f.Close()
	root := "searxng-" + searxngCommit + "/"
	srcRoot := filepath.Join(appDir, "src", "searx")
	if err := mkdirPrivate(srcRoot); err != nil {
		return err
	}
	tr := tar.NewReader(f)
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
		isDir := hdr.Typeflag == tar.TypeDir
		switch hdr.Typeflag {
		case tar.TypeReg, tar.TypeRegA, tar.TypeDir:
		default:
			continue
		}
		raw := strings.ReplaceAll(hdr.Name, "\\", "/")
		raw = strings.TrimPrefix(raw, "./")
		if !strings.HasPrefix(raw, root) {
			continue
		}
		rel := strings.TrimPrefix(raw, root)
		if isDir {
			rel = strings.TrimSuffix(rel, "/")
		}
		if rel == "" {
			continue
		}
		// Other parts of the archive are not extracted, and some have names Windows refuses.
		if rel != "LICENSE" && rel != "searx" && !strings.HasPrefix(rel, "searx/") {
			continue
		}
		clean, err := safeArchiveRel(rel)
		if err != nil {
			return err
		}
		var dest, base string
		switch {
		case clean == "LICENSE":
			if isDir {
				continue
			}
			dest, base = filepath.Join(appDir, "LICENSE"), appDir
		case clean == "searx":
			if !isDir {
				continue
			}
			dest, base = srcRoot, srcRoot
		case strings.HasPrefix(clean, "searx/"):
			dest = filepath.Join(srcRoot, filepath.FromSlash(strings.TrimPrefix(clean, "searx/")))
			base = srcRoot
		default:
			continue
		}
		if !withinDir(base, dest) {
			return errors.New("archive contains an unsafe path")
		}
		if isDir {
			if err := mkdirPrivate(dest); err != nil {
				return err
			}
			continue
		}
		if err := mkdirPrivate(filepath.Dir(dest)); err != nil {
			return err
		}
		out, err := os.OpenFile(dest, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
		if err != nil {
			return err
		}
		_, copyErr := io.Copy(out, tr)
		closeErr := out.Close()
		if copyErr != nil {
			return copyErr
		}
		if closeErr != nil {
			return closeErr
		}
		_ = os.Chmod(dest, 0o600)
	}
	return nil
}

func runUVCommand(ctx context.Context, exe string, env []string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, exe, args...)
	cmd.Env = env
	hideWindow(cmd)
	var stderr strings.Builder
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		lines := strings.Split(strings.TrimSpace(stderr.String()), "\n")
		if last := strings.TrimSpace(lines[len(lines)-1]); last != "" {
			if len(last) > 300 {
				last = last[:300]
			}
			return "", errors.New(last)
		}
		return "", err
	}
	return string(out), nil
}

func (m *Manager) installNative(ctx context.Context) error {
	target, ok := uvTargets[m.platform]
	if !ok {
		return ErrNoRuntime
	}
	native := m.nativeDir()
	uvDir := filepath.Join(native, "uv")
	pythonDir := filepath.Join(native, "python")
	cacheDir := filepath.Join(native, "cache")
	appDir := filepath.Join(native, "app")
	for _, dir := range []string{
		native, uvDir, pythonDir, cacheDir,
		appDir, filepath.Join(appDir, "src"), filepath.Join(appDir, "src", "searx"), filepath.Join(appDir, "tmp"),
	} {
		if err := mkdirPrivate(dir); err != nil {
			return fmt.Errorf("SearXNG's directory could not be created: %w", err)
		}
	}

	uvSHA := m.uvSHA
	if uvSHA == "" {
		uvSHA = target.sha256
	}
	uvArchive := filepath.Join(cacheDir, target.archive)
	uvURL := strings.TrimRight(m.uvBaseURL, "/") + "/" + target.archive
	if err := m.download(ctx, uvURL, uvArchive, uvDownloadLimit, uvSHA); err != nil {
		if errors.Is(err, errDownloadMismatch) {
			return err
		}
		return fmt.Errorf("uv could not be downloaded: %w", err)
	}
	uvExe := filepath.Join(uvDir, m.uvExeName())
	if err := extractUV(uvArchive, uvExe); err != nil {
		return fmt.Errorf("uv could not be extracted: %w", err)
	}

	sourceArchive := filepath.Join(cacheDir, "searxng.tar.gz")
	if err := m.download(ctx, m.sourceURL, sourceArchive, sourceDownloadLimit, ""); err != nil {
		return fmt.Errorf("SearXNG's source could not be downloaded: %w", err)
	}
	sourceTar := filepath.Join(cacheDir, "searxng.tar")
	if err := decompressAndCheck(ctx, sourceArchive, sourceTar, tarDecompressLimit, m.sourceSHA); err != nil {
		if errors.Is(err, errDownloadMismatch) {
			return err
		}
		return fmt.Errorf("SearXNG's source could not be read: %w", err)
	}
	if err := extractSource(sourceTar, appDir); err != nil {
		return err
	}
	if err := writePrivateFile(filepath.Join(appDir, "run.py"), nativeRunPy, 0o600); err != nil {
		return fmt.Errorf("SearXNG's runner could not be written: %w", err)
	}
	requirements := filepath.Join(cacheDir, "requirements.lock")
	if err := writePrivateFile(requirements, nativeRequirements, 0o600); err != nil {
		return fmt.Errorf("SearXNG's package list could not be written: %w", err)
	}

	env := m.uvEnv()
	if _, err := m.uvRun(ctx, uvExe, env, "python", "install", "--managed-python", "--no-bin", "3.12"); err != nil {
		return fmt.Errorf("Python could not be installed: %w", err)
	}
	out, err := m.uvRun(ctx, uvExe, env, "python", "find", "--managed-python", "--no-project", "3.12")
	if err != nil {
		return fmt.Errorf("Python could not be found: %w", err)
	}
	py := strings.TrimSpace(out)
	if py == "" {
		return errors.New("Python could not be found")
	}
	m.mu.Lock()
	m.pythonExe = py
	m.mu.Unlock()

	libs := filepath.Join(appDir, "libs")
	if err := os.RemoveAll(libs); err != nil {
		return fmt.Errorf("SearXNG's package directory could not be cleared: %w", err)
	}
	if err := mkdirPrivate(libs); err != nil {
		return fmt.Errorf("SearXNG's package directory could not be created: %w", err)
	}
	if _, err := m.uvRun(ctx, uvExe, env, "pip", "install", "--python", py, "--target", libs,
		"--only-binary", ":all:", "--require-hashes", "-r", requirements); err != nil {
		return fmt.Errorf("SearXNG's packages could not be installed: %w", err)
	}
	if err := removeAllRetry(cacheDir, 5); err != nil {
		return fmt.Errorf("SearXNG's temporary files could not be removed: %w", err)
	}
	return nil
}

func (m *Manager) cachedPython() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.pythonExe
}

func (m *Manager) setCachedPython(py string) {
	m.mu.Lock()
	m.pythonExe = py
	m.mu.Unlock()
}

func findPythonIn(root, platform string) string {
	var found string
	_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil || found != "" {
			return nil
		}
		if d.IsDir() {
			return nil
		}
		base := strings.ToLower(d.Name())
		if strings.HasPrefix(platform, "windows/") {
			if base == "python.exe" {
				found = p
				return fs.SkipAll
			}
			return nil
		}
		if base == "python3.12" || base == "python3" {
			found = p
			return fs.SkipAll
		}
		return nil
	})
	return found
}

func (m *Manager) resolvePython(ctx context.Context) (string, error) {
	if py := m.cachedPython(); py != "" {
		return py, nil
	}
	native := m.nativeDir()
	uvExe := filepath.Join(native, "uv", m.uvExeName())
	var lastErr error
	if out, err := m.uvRun(ctx, uvExe, m.uvEnv(), "python", "find", "--managed-python", "--no-project", "3.12"); err == nil {
		if py := strings.TrimSpace(out); py != "" {
			m.setCachedPython(py)
			return py, nil
		}
	} else {
		lastErr = err
	}
	if py := findPythonIn(filepath.Join(native, "python"), m.platform); py != "" {
		m.setCachedPython(py)
		return py, nil
	}
	if lastErr != nil {
		return "", fmt.Errorf("Python could not be found: %w", lastErr)
	}
	return "", errors.New("Python could not be found")
}

func (m *Manager) verifyNativeChild(ctx context.Context, child *nativeChild, base string) error {
	vctx, cancel := context.WithCancel(ctx)
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- m.verify(vctx, base) }()
	select {
	case err := <-done:
		if err != nil {
			return err
		}
		if !child.alive() {
			return errStoppedEarly
		}
		return nil
	case <-child.done:
		cancel()
		return errStoppedEarly
	case <-ctx.Done():
		cancel()
		return ctx.Err()
	}
}

func (m *Manager) waitNativeChild(ctx context.Context, child *nativeChild, base string) error {
	wctx, cancel := context.WithCancel(ctx)
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- m.waitNative(wctx, base) }()
	select {
	case err := <-done:
		if err != nil {
			return err
		}
		if !child.alive() {
			return errStoppedEarly
		}
		return nil
	case <-child.done:
		cancel()
		return errStoppedEarly
	case <-ctx.Done():
		cancel()
		return ctx.Err()
	}
}

func waitNativeReady(ctx context.Context, baseURL string) error {
	ctx, cancel := context.WithTimeout(ctx, readyTimeout)
	defer cancel()
	client := &http.Client{Timeout: 2 * time.Second, Transport: &http.Transport{Proxy: nil}}
	var last error
	for {
		if last = probeNative(ctx, client, baseURL); last == nil {
			return nil
		}
		select {
		case <-ctx.Done():
			return last
		case <-time.After(250 * time.Millisecond):
		}
	}
}

func probeNative(ctx context.Context, client *http.Client, baseURL string) error {
	u, err := url.Parse(baseURL)
	if err != nil {
		return err
	}
	conn, err := net.DialTimeout("tcp", u.Host, 500*time.Millisecond)
	if err == nil {
		_ = conn.Close()
		return nil
	}
	hctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(hctx, http.MethodGet, strings.TrimRight(baseURL, "/")+"/healthz", nil)
	if err != nil {
		return err
	}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	_ = resp.Body.Close()
	if resp.StatusCode == http.StatusOK {
		return nil
	}
	return fmt.Errorf("HTTP %d", resp.StatusCode)
}

func (m *Manager) setupNativeFresh(ctx context.Context, save func(string) error) (err error) {
	native := m.nativeDir()
	defer func() {
		if err != nil {
			m.stopChild(childStopTimeout)
			_ = removeAllRetry(native, 10)
		}
	}()
	m.stopChild(childStopTimeout)
	if err := removeAllRetry(native, 10); err != nil {
		return fmt.Errorf("SearXNG's directory could not be cleared: %w", err)
	}
	if err := m.installNative(ctx); err != nil {
		return err
	}
	m.setStep(StepStart)
	port, err := freePort()
	if err != nil {
		return err
	}
	py, err := m.resolvePython(ctx)
	if err != nil {
		return err
	}
	child, err := m.launchNative(ctx, py, port)
	if err != nil {
		return err
	}
	base := nativeBase(port)
	m.setStep(StepVerify)
	if err := m.verifyNativeChild(ctx, child, base); err != nil {
		if errors.Is(err, errStoppedEarly) {
			return err
		}
		return fmt.Errorf("SearXNG started but did not answer a test search: %w", err)
	}
	if save != nil {
		if err := save(base); err != nil {
			return fmt.Errorf("SearXNG is running, but its address could not be saved: %w", err)
		}
	}
	if err := m.writeInstalled(nativeVersion, port); err != nil {
		return fmt.Errorf("SearXNG could not be recorded: %w", err)
	}
	return nil
}

func (m *Manager) setupNativeRestart(ctx context.Context, save func(string) error, inst nativeInstall) (err error) {
	defer func() {
		if err != nil {
			m.stopChild(childStopTimeout)
		}
	}()
	m.stopChild(childStopTimeout)
	port := inst.Port
	if !portFree(port) {
		port, err = freePort()
		if err != nil {
			return err
		}
	}
	py, err := m.resolvePython(ctx)
	if err != nil {
		return err
	}
	child, err := m.launchNative(ctx, py, port)
	if err != nil {
		return err
	}
	base := nativeBase(port)
	m.setStep(StepVerify)
	if err := m.verifyNativeChild(ctx, child, base); err != nil {
		if errors.Is(err, errStoppedEarly) {
			return err
		}
		return fmt.Errorf("SearXNG started but did not answer a test search: %w", err)
	}
	if save != nil {
		if err := save(base); err != nil {
			return fmt.Errorf("SearXNG is running, but its address could not be saved: %w", err)
		}
	}
	if err := m.writeInstalled(nativeVersion, port); err != nil {
		return fmt.Errorf("SearXNG could not be recorded: %w", err)
	}
	return nil
}

func (m *Manager) removeNative(inst nativeInstall) (string, error) {
	m.stopChild(childStopTimeout)
	if err := removeAllRetry(m.nativeDir(), 10); err != nil {
		return "", fmt.Errorf("SearXNG could not be removed: %w", err)
	}
	m.setCachedPython("")
	return nativeBase(inst.Port), nil
}

// Start restarts a previously installed native instance on the port recorded
// in installed.json. It returns at once and reports errors through Status.
func (m *Manager) Start(ctx context.Context, current string, save func(string) error) error {
	inst, ok := m.readInstalled()
	if !ok {
		return nil
	}
	if strings.TrimRight(strings.TrimSpace(current), "/") != nativeBase(inst.Port) {
		return nil
	}
	if err := m.begin(methodNative, StepStart); err != nil {
		return err
	}
	work, cancel := context.WithTimeout(context.WithoutCancel(ctx), setupTimeout)
	go func() {
		defer cancel()
		m.finish(m.startInstalled(work, inst, save))
	}()
	return nil
}

func (m *Manager) startInstalled(ctx context.Context, inst nativeInstall, save func(string) error) (err error) {
	defer func() {
		if err != nil {
			m.stopChild(childStopTimeout)
		}
	}()
	m.stopChild(childStopTimeout)
	port := inst.Port
	changed := false
	if !portFree(port) {
		port, err = freePort()
		if err != nil {
			return err
		}
		changed = true
	}
	py, err := m.resolvePython(ctx)
	if err != nil {
		return err
	}
	child, err := m.launchNative(ctx, py, port)
	if err != nil {
		return err
	}
	base := nativeBase(port)
	if err := m.waitNativeChild(ctx, child, base); err != nil {
		if errors.Is(err, errStoppedEarly) {
			return err
		}
		return fmt.Errorf("SearXNG did not start: %w", err)
	}
	if changed {
		if save != nil {
			if err := save(base); err != nil {
				return fmt.Errorf("SearXNG is running, but its address could not be saved: %w", err)
			}
		}
		if err := m.writeInstalled(nativeVersion, port); err != nil {
			return fmt.Errorf("SearXNG could not be recorded: %w", err)
		}
	}
	return nil
}
