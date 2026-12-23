package searxng

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestMain(m *testing.M) {
	if os.Getenv("SEARXNG_TEST_HELPER") == "1" {
		_, _ = io.Copy(io.Discard, os.Stdin)
		os.Exit(0)
	}
	os.Exit(m.Run())
}

type tarFile struct {
	name    string
	body    string
	dir     bool
	symlink string
}

func buildTar(t *testing.T, files []tarFile) []byte {
	t.Helper()
	var buf bytes.Buffer
	tw := tar.NewWriter(&buf)
	for _, f := range files {
		hdr := &tar.Header{Name: f.name, Mode: 0o644, Typeflag: tar.TypeReg, Size: int64(len(f.body)), ModTime: time.Unix(0, 0)}
		if f.dir {
			hdr.Typeflag = tar.TypeDir
			hdr.Mode = 0o755
			hdr.Size = 0
		} else if f.symlink != "" {
			hdr.Typeflag = tar.TypeSymlink
			hdr.Mode = 0o777
			hdr.Linkname = f.symlink
			hdr.Size = 0
		}
		if err := tw.WriteHeader(hdr); err != nil {
			t.Fatal(err)
		}
		if !f.dir && f.symlink == "" {
			if _, err := tw.Write([]byte(f.body)); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func gzipData(t *testing.T, data []byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	if _, err := zw.Write(data); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func shaHex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func buildSourceArchive(t *testing.T) (compressed []byte, tarSHA string) {
	t.Helper()
	root := "searxng-" + searxngCommit + "/"
	raw := buildTar(t, []tarFile{
		{name: root, dir: true},
		{name: root + "searx/", dir: true},
		{name: root + "searx/webapp.py", body: "print('ok')\n"},
		{name: root + "LICENSE", body: "MIT License\n"},
	})
	return gzipData(t, raw), shaHex(raw)
}

func buildUVArchive(t *testing.T, platform string) (compressed []byte, archiveSHA string) {
	t.Helper()
	target := uvTargets[platform]
	exe := "uv"
	if strings.HasPrefix(platform, "windows/") {
		exe = "uv.exe"
	}
	if strings.HasSuffix(target.archive, ".zip") {
		var buf bytes.Buffer
		zw := zip.NewWriter(&buf)
		w, err := zw.Create("uv-dir/" + exe)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte("fake uv")); err != nil {
			t.Fatal(err)
		}
		if err := zw.Close(); err != nil {
			t.Fatal(err)
		}
		compressed = buf.Bytes()
	} else {
		raw := buildTar(t, []tarFile{{name: "uv-dir/" + exe, body: "fake uv"}})
		compressed = gzipData(t, raw)
	}
	return compressed, shaHex(compressed)
}

func serveArchives(t *testing.T, platform string, uvBytes, srcBytes []byte) *httptest.Server {
	t.Helper()
	target := uvTargets[platform].archive
	mux := http.NewServeMux()
	mux.HandleFunc("/"+target, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(uvBytes)
	})
	mux.HandleFunc("/source.tar.gz", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(srcBytes)
	})
	ts := httptest.NewTLSServer(mux)
	t.Cleanup(ts.Close)
	return ts
}

type uvCall struct {
	exe  string
	env  []string
	args []string
}

type testRig struct {
	m *Manager

	mu      sync.Mutex
	uvCalls []uvCall
	specs   []processSpec
	procs   []*fakeProcess
}

func (r *testRig) uv(_ context.Context, exe string, env []string, args ...string) (string, error) {
	r.mu.Lock()
	r.uvCalls = append(r.uvCalls, uvCall{
		exe:  exe,
		env:  append([]string(nil), env...),
		args: append([]string(nil), args...),
	})
	r.mu.Unlock()
	if len(args) >= 2 && args[0] == "python" && args[1] == "find" {
		return filepath.Join(r.m.nativeDir(), "python", "bin", "python3.12"), nil
	}
	return "", nil
}

func copyProcessSpec(spec processSpec) processSpec {
	spec.args = append([]string(nil), spec.args...)
	spec.env = append([]string(nil), spec.env...)
	return spec
}

func (r *testRig) start(_ context.Context, spec processSpec) (nativeProc, error) {
	p := newFakeProcess()
	r.mu.Lock()
	r.specs = append(r.specs, copyProcessSpec(spec))
	r.procs = append(r.procs, p)
	r.mu.Unlock()
	return p, nil
}

func (r *testRig) startExited(_ context.Context, spec processSpec) (nativeProc, error) {
	r.mu.Lock()
	r.specs = append(r.specs, copyProcessSpec(spec))
	r.mu.Unlock()
	return newExitProcess(), nil
}

func (r *testRig) uvSnapshot() []uvCall {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]uvCall, len(r.uvCalls))
	for i, call := range r.uvCalls {
		out[i] = uvCall{
			exe:  call.exe,
			env:  append([]string(nil), call.env...),
			args: append([]string(nil), call.args...),
		}
	}
	return out
}

func (r *testRig) specSnapshot() []processSpec {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]processSpec, len(r.specs))
	for i, spec := range r.specs {
		out[i] = copyProcessSpec(spec)
	}
	return out
}

func (r *testRig) procSnapshot() []*fakeProcess {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]*fakeProcess(nil), r.procs...)
}

type fakeProcess struct {
	stopCh   chan struct{}
	killCh   chan struct{}
	stopOnce sync.Once
	killOnce sync.Once
}

func newFakeProcess() *fakeProcess {
	return &fakeProcess{stopCh: make(chan struct{}), killCh: make(chan struct{})}
}

func (p *fakeProcess) Wait() error {
	select {
	case <-p.stopCh:
	case <-p.killCh:
	}
	return nil
}

func (p *fakeProcess) SignalStop() {
	p.stopOnce.Do(func() { close(p.stopCh) })
}

func (p *fakeProcess) Kill() error {
	p.killOnce.Do(func() { close(p.killCh) })
	return nil
}

func (p *fakeProcess) stopped() bool {
	select {
	case <-p.stopCh:
		return true
	case <-p.killCh:
		return true
	default:
		return false
	}
}

type exitProcess struct {
	done chan struct{}
}

func newExitProcess() *exitProcess {
	ch := make(chan struct{})
	close(ch)
	return &exitProcess{done: ch}
}

func (p *exitProcess) Wait() error {
	<-p.done
	return errors.New("exit status 1")
}

func (p *exitProcess) SignalStop() {}

func (p *exitProcess) Kill() error { return nil }

type saveRecorder struct {
	mu    sync.Mutex
	bases []string
}

func (r *saveRecorder) save(base string) error {
	r.mu.Lock()
	r.bases = append(r.bases, base)
	r.mu.Unlock()
	return nil
}

func (r *saveRecorder) list() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]string(nil), r.bases...)
}

func newTestRig(t *testing.T, platform string) *testRig {
	t.Helper()
	uvBytes, uvSHA := buildUVArchive(t, platform)
	srcBytes, srcSHA := buildSourceArchive(t)
	ts := serveArchives(t, platform, uvBytes, srcBytes)
	m := New(filepath.Join(t.TempDir(), "searxng"))
	m.platform = platform
	m.uvBaseURL = ts.URL + "/"
	m.sourceURL = ts.URL + "/source.tar.gz"
	m.uvSHA = uvSHA
	m.sourceSHA = srcSHA
	m.httpClient = ts.Client()
	m.lookPath = func(string) (string, error) { return "", errors.New("missing") }
	m.verify = func(context.Context, string) error { return nil }
	m.waitNative = func(context.Context, string) error { return nil }
	rig := &testRig{m: m}
	m.uvRun = rig.uv
	m.startProcess = rig.start
	t.Cleanup(m.Close)
	return rig
}

func newStartRig(t *testing.T, dir, platform string) *testRig {
	t.Helper()
	m := New(dir)
	m.platform = platform
	m.lookPath = func(string) (string, error) { return "", errors.New("missing") }
	m.waitNative = func(context.Context, string) error { return nil }
	rig := &testRig{m: m}
	m.uvRun = rig.uv
	m.startProcess = rig.start
	t.Cleanup(m.Close)
	return rig
}

func portFromBase(t *testing.T, base string) int {
	t.Helper()
	u, err := url.Parse(base)
	if err != nil {
		t.Fatal(err)
	}
	port, err := strconv.Atoi(u.Port())
	if err != nil {
		t.Fatal(err)
	}
	return port
}

func envFindFold(env []string, key string) (string, bool) {
	for _, entry := range env {
		k, v, ok := strings.Cut(entry, "=")
		if ok && strings.EqualFold(k, key) {
			return v, true
		}
	}
	return "", false
}

func envAnyValue(env []string, value string) bool {
	for _, entry := range env {
		_, v, ok := strings.Cut(entry, "=")
		if ok && v == value {
			return true
		}
	}
	return false
}

func requireEnvFold(t *testing.T, env []string, key, want string) {
	t.Helper()
	got, ok := envFindFold(env, key)
	if !ok || got != want {
		t.Errorf("%s = %q (present %v), want %q", key, got, ok, want)
	}
}

func assertNoSecretEnv(t *testing.T, env []string) {
	t.Helper()
	for _, entry := range env {
		key, value, _ := strings.Cut(entry, "=")
		upper := strings.ToUpper(key)
		if strings.Contains(upper, "COMMANDCODE") || strings.Contains(upper, "API_KEY") || strings.Contains(upper, "SECRET") {
			t.Errorf("environment leaked sensitive key %q", key)
		}
		if strings.Contains(value, "top-secret") || strings.Contains(value, "another-secret") {
			t.Errorf("environment leaked a secret value for %q", key)
		}
	}
}

func TestNativeSetupHappyPath(t *testing.T) {
	t.Setenv("COMMANDCODE_API_KEY", "top-secret")
	t.Setenv("OPENAI_API_KEY", "another-secret")
	for _, platform := range []string{"linux/amd64", "windows/amd64"} {
		t.Run(platform, func(t *testing.T) {
			rig := newTestRig(t, platform)
			m := rig.m
			rec := &saveRecorder{}
			if err := m.Setup(context.Background(), rec.save); err != nil {
				t.Fatal(err)
			}
			status := waitIdle(t, m)
			if status.State != "idle" || !status.Managed || !status.Running || status.Method != methodNative || !status.CanSetUp {
				t.Fatalf("status = %+v", status)
			}
			saves := rec.list()
			if len(saves) != 1 {
				t.Fatalf("saved addresses = %v", saves)
			}
			base := saves[0]
			port := portFromBase(t, base)
			native := m.nativeDir()

			for _, rel := range []string{
				filepath.Join("uv", m.uvExeName()),
				"python",
				"app", filepath.Join("app", "src", "searx", "webapp.py"),
				filepath.Join("app", "LICENSE"), filepath.Join("app", "run.py"),
				filepath.Join("app", "settings.yml"), filepath.Join("app", "tmp"),
				filepath.Join("app", "libs"), "installed.json",
			} {
				if _, err := os.Stat(filepath.Join(native, rel)); err != nil {
					t.Errorf("missing %s: %v", rel, err)
				}
			}
			if _, err := os.Stat(filepath.Join(native, "cache")); !os.IsNotExist(err) {
				t.Errorf("cache directory was left behind: %v", err)
			}
			if got, err := os.ReadFile(filepath.Join(native, "app", "src", "searx", "webapp.py")); err != nil || string(got) != "print('ok')\n" {
				t.Errorf("webapp.py = %q, %v", got, err)
			}
			if got, err := os.ReadFile(filepath.Join(native, "app", "LICENSE")); err != nil || string(got) != "MIT License\n" {
				t.Errorf("LICENSE = %q, %v", got, err)
			}
			if got, err := os.ReadFile(filepath.Join(native, "app", "run.py")); err != nil || !bytes.Equal(got, nativeRunPy) {
				t.Errorf("run.py mismatch: %v", err)
			}
			settings, err := os.ReadFile(filepath.Join(native, "app", "settings.yml"))
			if err != nil || !strings.Contains(string(settings), "- json") || !strings.Contains(string(settings), "secret_key:") {
				t.Errorf("settings.yml = %q, %v", settings, err)
			}
			installedRaw, err := os.ReadFile(filepath.Join(native, "installed.json"))
			if err != nil {
				t.Fatal(err)
			}
			var raw map[string]any
			if err := json.Unmarshal(installedRaw, &raw); err != nil {
				t.Fatal(err)
			}
			if len(raw) != 2 || raw["version"] != nativeVersion || int(raw["port"].(float64)) != port {
				t.Errorf("installed.json = %s", installedRaw)
			}
			if inst, ok := m.readInstalled(); !ok || inst.Version != nativeVersion || inst.Port != port {
				t.Errorf("readInstalled = %+v, %v", inst, ok)
			}
			if runtime.GOOS != "windows" {
				for _, rel := range []string{filepath.Join("app", "settings.yml"), "installed.json"} {
					info, err := os.Stat(filepath.Join(native, rel))
					if err != nil || info.Mode().Perm() != 0o600 {
						t.Errorf("%s mode = %v, %v; want 0600", rel, info.Mode().Perm(), err)
					}
				}
				for _, rel := range []string{"app", filepath.Join("app", "tmp"), "uv"} {
					info, err := os.Stat(filepath.Join(native, rel))
					if err != nil || info.Mode().Perm() != 0o700 {
						t.Errorf("%s mode = %v, %v; want 0700", rel, info.Mode().Perm(), err)
					}
				}
				if info, err := os.Stat(filepath.Join(native, "uv", m.uvExeName())); err != nil || info.Mode().Perm() != 0o700 {
					t.Errorf("uv mode = %v, %v; want 0700", info.Mode().Perm(), err)
				}
			}

			calls := rig.uvSnapshot()
			if len(calls) != 3 {
				t.Fatalf("uv calls = %d: %+v", len(calls), calls)
			}
			if !slices.Equal(calls[0].args, []string{"python", "install", "--managed-python", "--no-bin", "3.12"}) {
				t.Errorf("python install args = %v", calls[0].args)
			}
			if !slices.Equal(calls[1].args, []string{"python", "find", "--managed-python", "--no-project", "3.12"}) {
				t.Errorf("python find args = %v", calls[1].args)
			}
			pipArgs := calls[2].args
			if len(pipArgs) < 2 || pipArgs[0] != "pip" || pipArgs[1] != "install" {
				t.Errorf("pip args = %v", pipArgs)
			}
			for _, want := range []string{"--only-binary", ":all:", "--require-hashes", "-r"} {
				if !slices.Contains(pipArgs, want) {
					t.Errorf("pip args lack %q: %v", want, pipArgs)
				}
			}
			if !slices.Contains(pipArgs, filepath.Join(native, "app", "libs")) {
				t.Errorf("pip args lack target: %v", pipArgs)
			}
			if !slices.Contains(pipArgs, filepath.Join(native, "cache", "requirements.lock")) {
				t.Errorf("pip args lack requirements file: %v", pipArgs)
			}
			for _, call := range calls {
				if call.exe != filepath.Join(native, "uv", m.uvExeName()) {
					t.Errorf("uv executable = %q", call.exe)
				}
				assertNoSecretEnv(t, call.env)
				requireEnvFold(t, call.env, "UV_PYTHON_INSTALL_DIR", filepath.Join(native, "python"))
				requireEnvFold(t, call.env, "UV_CACHE_DIR", filepath.Join(native, "cache"))
				requireEnvFold(t, call.env, "UV_NO_CONFIG", "1")
				requireEnvFold(t, call.env, "UV_NO_PROGRESS", "1")
			}

			specs := rig.specSnapshot()
			if len(specs) != 1 {
				t.Fatalf("process starts = %d", len(specs))
			}
			spec := specs[0]
			if spec.exe != filepath.Join(native, "python", "bin", "python3.12") {
				t.Errorf("python executable = %q", spec.exe)
			}
			if spec.dir != native {
				t.Errorf("working directory = %q, want %q", spec.dir, native)
			}
			if !slices.Equal(spec.args, []string{"-I", "app/run.py", "app", strconv.Itoa(port)}) {
				t.Errorf("process args = %v", spec.args)
			}
			if spec.logPath != filepath.Join(native, "app", "searxng.log") {
				t.Errorf("log path = %q", spec.logPath)
			}
			assertNoSecretEnv(t, spec.env)
			requireEnvFold(t, spec.env, "SEARXNG_SETTINGS_PATH", filepath.Join(native, "app", "settings.yml"))
			for _, key := range []string{"TEMP", "TMP", "TMPDIR", "HOME"} {
				requireEnvFold(t, spec.env, key, filepath.Join(native, "app", "tmp"))
			}
			requireEnvFold(t, spec.env, "PYTHONUTF8", "1")
		})
	}
}

func TestNativeSetupHashMismatchLeavesNothing(t *testing.T) {
	for _, tc := range []struct {
		name   string
		mutate func(*Manager)
	}{
		{"uv", func(m *Manager) { m.uvSHA = strings.Repeat("0", 64) }},
		{"source", func(m *Manager) { m.sourceSHA = strings.Repeat("0", 64) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rig := newTestRig(t, "linux/amd64")
			m := rig.m
			tc.mutate(m)
			rec := &saveRecorder{}
			if err := m.Setup(context.Background(), rec.save); err != nil {
				t.Fatal(err)
			}
			status := waitIdle(t, m)
			if status.State != "failed" || !strings.Contains(status.Error, "the downloaded file is not the expected one") {
				t.Fatalf("status = %+v", status)
			}
			if len(rec.list()) != 0 {
				t.Errorf("address saved after failure: %v", rec.list())
			}
			if _, err := os.Stat(m.nativeDir()); !os.IsNotExist(err) {
				t.Errorf("native directory left behind: %v", err)
			}
		})
	}
}

func writeTarFile(t *testing.T, files []tarFile) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "archive.tar")
	if err := os.WriteFile(path, buildTar(t, files), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestSourceExtractionSkipsLinksAndRejectsTraversal(t *testing.T) {
	root := "searxng-" + searxngCommit + "/"
	t.Run("symlink", func(t *testing.T) {
		appDir := filepath.Join(t.TempDir(), "app")
		outside := filepath.Join(t.TempDir(), "outside.txt")
		tarPath := writeTarFile(t, []tarFile{
			{name: root, dir: true},
			{name: root + "searx/", dir: true},
			{name: root + "searx/webapp.py", body: "ok"},
			{name: root + "searx/link", symlink: outside},
			// SearXNG ships names like this one, which Windows refuses; they are not needed.
			{name: root + "utils/searxng.conf:socket", body: "skip"},
			{name: root + "LICENSE", body: "MIT"},
		})
		if err := extractSource(tarPath, appDir); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(filepath.Join(appDir, "src", "searx", "webapp.py")); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Lstat(filepath.Join(appDir, "src", "searx", "link")); !os.IsNotExist(err) {
			t.Fatalf("symlink was extracted: %v", err)
		}
		if _, err := os.Lstat(outside); !os.IsNotExist(err) {
			t.Fatalf("symlink target was created: %v", err)
		}
	})
	t.Run("traversal", func(t *testing.T) {
		parent := t.TempDir()
		appDir := filepath.Join(parent, "native", "app")
		tarPath := writeTarFile(t, []tarFile{
			{name: root + "searx/../../../outside.txt", body: "evil"},
		})
		if err := extractSource(tarPath, appDir); err == nil {
			t.Fatal("traversal entry was accepted")
		}
		for _, candidate := range []string{
			filepath.Join(parent, "native", "outside.txt"),
			filepath.Join(parent, "outside.txt"),
			filepath.Join(appDir, "outside.txt"),
		} {
			if _, err := os.Stat(candidate); !os.IsNotExist(err) {
				t.Fatalf("path traversal wrote %s", candidate)
			}
		}
	})
}

func TestDownloadRefusesNonHTTPS(t *testing.T) {
	t.Run("initial", func(t *testing.T) {
		ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			t.Error("http server was contacted")
		}))
		defer ts.Close()
		dest := filepath.Join(t.TempDir(), "file")
		if err := downloadToFile(context.Background(), ts.Client(), ts.URL+"/file", dest, 1024, ""); err == nil {
			t.Fatal("plain http download was accepted")
		}
		if _, err := os.Stat(dest); !os.IsNotExist(err) {
			t.Fatalf("file left behind: %v", err)
		}
	})
	t.Run("redirect", func(t *testing.T) {
		ts := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, "http://example.invalid/file", http.StatusFound)
		}))
		defer ts.Close()
		dest := filepath.Join(t.TempDir(), "file")
		if err := downloadToFile(context.Background(), ts.Client(), ts.URL+"/file", dest, 1024, ""); err == nil {
			t.Fatal("http redirect was accepted")
		}
		if _, err := os.Stat(dest); !os.IsNotExist(err) {
			t.Fatalf("file left behind: %v", err)
		}
	})
}

func TestNativeEnvironmentAllowlistsExcludeSecrets(t *testing.T) {
	t.Setenv("COMMANDCODE_API_KEY", "top-secret")
	t.Setenv("OPENAI_API_KEY", "another-secret")
	t.Setenv("HTTP_PROXY", "http://proxy.example:3128")
	t.Setenv("https_proxy", "http://lowerproxy.example:3128")
	t.Setenv("SSL_CERT_FILE", "/tmp/test-cert.pem")
	t.Setenv("SSL_CERT_DIR", "/tmp/test-certs")
	m := New(filepath.Join(t.TempDir(), "searxng"))
	tmp := filepath.Join(t.TempDir(), "tmp")
	settings := filepath.Join(t.TempDir(), "settings.yml")
	uv := m.uvEnv()
	sx := searxngEnv(tmp, settings)
	for name, env := range map[string][]string{"uv": uv, "searxng": sx} {
		assertNoSecretEnv(t, env)
		requireEnvFold(t, env, "SSL_CERT_FILE", "/tmp/test-cert.pem")
		requireEnvFold(t, env, "SSL_CERT_DIR", "/tmp/test-certs")
		if !envAnyValue(env, "http://proxy.example:3128") {
			t.Errorf("%s env lacks HTTP proxy", name)
		}
		if !envAnyValue(env, "http://lowerproxy.example:3128") {
			t.Errorf("%s env lacks lower-case proxy", name)
		}
	}
	requireEnvFold(t, uv, "UV_PYTHON_INSTALL_DIR", filepath.Join(m.nativeDir(), "python"))
	requireEnvFold(t, uv, "UV_CACHE_DIR", filepath.Join(m.nativeDir(), "cache"))
	requireEnvFold(t, uv, "UV_NO_CONFIG", "1")
	requireEnvFold(t, uv, "UV_NO_PROGRESS", "1")
	requireEnvFold(t, sx, "SEARXNG_SETTINGS_PATH", settings)
	requireEnvFold(t, sx, "PYTHONUTF8", "1")
	for _, key := range []string{"TEMP", "TMP", "TMPDIR", "HOME"} {
		requireEnvFold(t, sx, key, tmp)
	}
}

func TestNativeSetupFailsAtOnceWhenChildExits(t *testing.T) {
	rig := newTestRig(t, "linux/amd64")
	m := rig.m
	m.startProcess = rig.startExited
	m.verify = func(ctx context.Context, _ string) error {
		<-ctx.Done()
		return ctx.Err()
	}
	rec := &saveRecorder{}
	if err := m.Setup(context.Background(), rec.save); err != nil {
		t.Fatal(err)
	}
	status := waitIdle(t, m)
	if status.State != "failed" || !strings.Contains(status.Error, "SearXNG stopped while starting") {
		t.Fatalf("status = %+v", status)
	}
	if len(rec.list()) != 0 {
		t.Errorf("address saved after failure: %v", rec.list())
	}
	if _, err := os.Stat(m.nativeDir()); !os.IsNotExist(err) {
		t.Errorf("native directory left behind: %v", err)
	}
}

func setupNativeForStart(t *testing.T) (dir, base string, port int) {
	t.Helper()
	rig := newTestRig(t, "linux/amd64")
	m := rig.m
	rec := &saveRecorder{}
	if err := m.Setup(context.Background(), rec.save); err != nil {
		t.Fatal(err)
	}
	status := waitIdle(t, m)
	if status.State != "idle" || !status.Running {
		t.Fatalf("setup status = %+v", status)
	}
	saves := rec.list()
	if len(saves) != 1 {
		t.Fatalf("saved addresses = %v", saves)
	}
	base = saves[0]
	port = portFromBase(t, base)
	m.Close()
	return m.dir, base, port
}

func TestStartReusesTheStoredPort(t *testing.T) {
	dir, base, port := setupNativeForStart(t)
	rig := newStartRig(t, dir, "linux/amd64")
	m := rig.m
	rec := &saveRecorder{}
	m.Start(context.Background(), base, rec.save)
	status := waitIdle(t, m)
	if status.State != "idle" || !status.Managed || !status.Running || status.Method != methodNative {
		t.Fatalf("status = %+v", status)
	}
	if len(rec.list()) != 0 {
		t.Errorf("save called without a port change: %v", rec.list())
	}
	specs := rig.specSnapshot()
	if len(specs) != 1 {
		t.Fatalf("process starts = %d", len(specs))
	}
	if got := specs[0].args[len(specs[0].args)-1]; got != strconv.Itoa(port) {
		t.Errorf("started on port %q, want %d", got, port)
	}
	if inst, ok := m.readInstalled(); !ok || inst.Port != port {
		t.Errorf("installed = %+v, %v", inst, ok)
	}
}

func TestStartTakesANewPortWhenTheStoredOneIsTaken(t *testing.T) {
	dir, base, port := setupNativeForStart(t)
	ln, err := net.Listen("tcp", "127.0.0.1:"+strconv.Itoa(port))
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	rig := newStartRig(t, dir, "linux/amd64")
	m := rig.m
	// An older install stays recorded as older, or setup would never update it.
	if err := m.writeInstalled("older", port); err != nil {
		t.Fatal(err)
	}
	rec := &saveRecorder{}
	m.Start(context.Background(), base, rec.save)
	status := waitIdle(t, m)
	if status.State != "idle" || !status.Managed || !status.Running {
		t.Fatalf("status = %+v", status)
	}
	saves := rec.list()
	if len(saves) != 1 {
		t.Fatalf("save calls = %v", saves)
	}
	newBase := saves[0]
	newPort := portFromBase(t, newBase)
	if newBase == base || newPort == port {
		t.Fatalf("new base = %q (old %q)", newBase, base)
	}
	if inst, ok := m.readInstalled(); !ok || inst.Port != newPort || inst.Version != "older" {
		t.Errorf("installed = %+v, %v; want version older, port %d", inst, ok, newPort)
	}
	specs := rig.specSnapshot()
	if len(specs) != 1 {
		t.Fatalf("process starts = %d", len(specs))
	}
	if got := specs[0].args[len(specs[0].args)-1]; got != strconv.Itoa(newPort) {
		t.Errorf("started on port %q, want %d", got, newPort)
	}
}

func TestStartDoesNothingWhenTheSavedAddressDiffers(t *testing.T) {
	dir, _, port := setupNativeForStart(t)
	rig := newStartRig(t, dir, "linux/amd64")
	m := rig.m
	rec := &saveRecorder{}
	other := "http://127.0.0.1:" + strconv.Itoa(port+1)
	m.Start(context.Background(), other, rec.save)
	status := m.Status(context.Background())
	if status.State != "idle" || status.Running {
		t.Fatalf("status = %+v", status)
	}
	if len(rig.specSnapshot()) != 0 || len(rec.list()) != 0 {
		t.Fatalf("started with a different saved address: specs=%d saves=%v", len(rig.specSnapshot()), rec.list())
	}
	if inst, ok := m.readInstalled(); !ok || inst.Port != port {
		t.Errorf("installed changed: %+v, %v", inst, ok)
	}
}

func TestStartFailsAtOnceWhenChildExits(t *testing.T) {
	dir, base, _ := setupNativeForStart(t)
	rig := newStartRig(t, dir, "linux/amd64")
	m := rig.m
	m.startProcess = rig.startExited
	m.waitNative = func(ctx context.Context, _ string) error {
		<-ctx.Done()
		return ctx.Err()
	}
	rec := &saveRecorder{}
	m.Start(context.Background(), base, rec.save)
	status := waitIdle(t, m)
	if status.State != "failed" || !strings.Contains(status.Error, "SearXNG stopped while starting") {
		t.Fatalf("status = %+v", status)
	}
	if _, err := os.Stat(m.nativeDir()); err != nil {
		t.Fatalf("installed native directory was removed: %v", err)
	}
}

func TestRemoveStopsTheNativeInstanceWithStoppedDocker(t *testing.T) {
	rig := newTestRig(t, "linux/amd64")
	m := rig.m
	rec := &saveRecorder{}
	if err := m.Setup(context.Background(), rec.save); err != nil {
		t.Fatal(err)
	}
	if status := waitIdle(t, m); status.State != "idle" || !status.Running {
		t.Fatalf("setup status = %+v", status)
	}
	saves := rec.list()
	if len(saves) != 1 {
		t.Fatalf("saved addresses = %v", saves)
	}
	base := saves[0]
	m.lookPath = func(name string) (string, error) {
		if name == "docker" {
			return "docker", nil
		}
		return "", errors.New("missing")
	}
	m.run = func(context.Context, string, ...string) (string, error) {
		return "", errors.New("daemon stopped")
	}
	got, err := m.Remove(context.Background())
	if err != nil || got != base {
		t.Fatalf("Remove = %q, %v; want %q", got, err, base)
	}
	if _, err := os.Stat(m.nativeDir()); !os.IsNotExist(err) {
		t.Errorf("native directory left behind: %v", err)
	}
	for _, p := range rig.procSnapshot() {
		if !p.stopped() {
			t.Errorf("child process was not stopped")
		}
	}
	status := m.Status(context.Background())
	if status.Managed || status.Running {
		t.Errorf("status after remove = %+v", status)
	}
}

func TestCloseStopsTheChildProcess(t *testing.T) {
	m := New(filepath.Join(t.TempDir(), "searxng"))
	m.lookPath = func(string) (string, error) { return "", errors.New("missing") }
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	m.startProcess = func(ctx context.Context, spec processSpec) (nativeProc, error) {
		spec.exe = exe
		spec.env = append(spec.env, "SEARXNG_TEST_HELPER=1")
		return startNativeProcess(ctx, spec)
	}
	t.Cleanup(m.Close)
	if err := m.writeInstalled(nativeVersion, 8123); err != nil {
		t.Fatal(err)
	}
	child, err := m.launchNative(context.Background(), exe, 8123)
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-child.done:
		t.Fatal("helper process exited before stdin was closed")
	case <-time.After(150 * time.Millisecond):
	}
	status := m.Status(context.Background())
	if !status.Managed || !status.Running || status.Method != methodNative {
		t.Fatalf("status = %+v", status)
	}
	started := time.Now()
	m.Close()
	if child.alive() {
		t.Fatal("child is still alive after Close")
	}
	if elapsed := time.Since(started); elapsed > 3*time.Second {
		t.Fatalf("Close took %v, want the child to exit when stdin closes", elapsed)
	}
	status = m.Status(context.Background())
	if status.Running {
		t.Fatalf("status after Close = %+v", status)
	}
	m.Close()
}
