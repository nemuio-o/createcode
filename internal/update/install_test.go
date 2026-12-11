package update

import (
	"archive/zip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func writeZip(t *testing.T, entries map[string]string) (string, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "release.zip")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	for name, content := range entries {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := io.WriteString(w, content); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(data)
	return path, hex.EncodeToString(sum[:])
}

func serveFile(t *testing.T, path string) *httptest.Server {
	t.Helper()
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.ServeFile(w, r, path)
	}))
	t.Cleanup(ts.Close)
	return ts
}

func exeName(name string) string {
	if runtime.GOOS == "windows" {
		return name + ".exe"
	}
	return name
}

func TestInstallReplacesRunningBinary(t *testing.T) {
	archive, sum := writeZip(t, map[string]string{
		exeName(fmt.Sprintf("createcode_0.0.4_%s_%s", runtime.GOOS, runtime.GOARCH)): "new cli",
	})
	ts := serveFile(t, archive)
	dir := t.TempDir()
	target := filepath.Join(dir, exeName("createcode"))
	if err := os.WriteFile(target, []byte("old cli"), 0o755); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 11, 19, 12, 0, 0, 0, time.UTC)
	result, err := Install(context.Background(), InstallOptions{
		Manifest:       Manifest{Version: "0.0.4", URL: ts.URL + "/release.zip", Sha256: sum},
		Dir:            dir,
		CurrentVersion: "0.0.3",
		Executable:     func() (string, error) { return target, nil },
		Now:            func() time.Time { return now },
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.Version != "0.0.4" || !result.RestartRequired {
		t.Fatalf("result = %+v", result)
	}
	data, err := os.ReadFile(target)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "new cli" {
		t.Fatalf("target = %q", data)
	}
	if len(result.Files) != 1 || result.Files[0].Name != exeName("createcode") {
		t.Fatalf("files = %+v", result.Files)
	}
}

func TestInstallRejectsChecksumMismatch(t *testing.T) {
	archive, _ := writeZip(t, map[string]string{"createcode_0.0.4_windows_amd64.exe": "new cli"})
	ts := serveFile(t, archive)
	dir := t.TempDir()
	target := filepath.Join(dir, "createcode.exe")
	if err := os.WriteFile(target, []byte("old cli"), 0o755); err != nil {
		t.Fatal(err)
	}
	_, err := Install(context.Background(), InstallOptions{
		Manifest: Manifest{Version: "0.0.4", URL: ts.URL + "/release.zip", Sha256: strings.Repeat("0", 64)},
		Dir:      dir,
	})
	if err == nil || !strings.Contains(err.Error(), "sha256 mismatch") {
		t.Fatalf("error = %v", err)
	}
	data, _ := os.ReadFile(target)
	if string(data) != "old cli" {
		t.Fatalf("target changed after failed install: %q", data)
	}
}

func TestInstallRequiresChecksum(t *testing.T) {
	_, err := Install(context.Background(), InstallOptions{
		Manifest: Manifest{Version: "0.0.4", URL: "https://example.test/release.zip"},
		Dir:      t.TempDir(),
	})
	if err == nil || !strings.Contains(err.Error(), "no sha256") {
		t.Fatalf("error = %v", err)
	}
}

func TestInstallRejectsPlainHTTPOutsideLoopback(t *testing.T) {
	_, err := Install(context.Background(), InstallOptions{
		Manifest: Manifest{Version: "0.0.4", URL: "http://example.test/release.zip", Sha256: strings.Repeat("a", 64)},
		Dir:      t.TempDir(),
	})
	if err == nil || !strings.Contains(err.Error(), "must use https") {
		t.Fatalf("error = %v", err)
	}
}

func TestInstallExtractsDesktopAndServer(t *testing.T) {
	archive, sum := writeZip(t, map[string]string{
		exeName("createcode"):                   "new cli",
		exeName("createcode-desktop"):           "new desktop",
		exeName("createcode-server"):            "new server",
		"README.md":                             "docs",
		"nested/" + exeName("createcode-extra"): "ignored",
	})
	ts := serveFile(t, archive)
	dir := t.TempDir()
	result, err := Install(context.Background(), InstallOptions{
		Manifest: Manifest{Version: "0.0.4", URL: ts.URL + "/release.zip", Sha256: sum},
		Dir:      dir,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Files) != 3 || result.RestartRequired {
		t.Fatalf("result = %+v", result)
	}
	for name, want := range map[string]string{
		exeName("createcode"):         "new cli",
		exeName("createcode-desktop"): "new desktop",
		exeName("createcode-server"):  "new server",
	} {
		data, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		if string(data) != want {
			t.Fatalf("%s = %q", name, data)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, exeName("createcode-extra"))); !os.IsNotExist(err) {
		t.Fatal("nested extra executable should not be installed")
	}
}

func TestCleanupOldBinaries(t *testing.T) {
	dir := t.TempDir()
	old := filepath.Join(dir, "createcode.exe.old-20260101T000000.000000000")
	if err := os.WriteFile(old, []byte("old"), 0o755); err != nil {
		t.Fatal(err)
	}
	CleanupOldBinaries(dir)
	if _, err := os.Stat(old); !os.IsNotExist(err) {
		t.Fatalf("old binary still exists: %v", err)
	}
}

func TestBinaryTarget(t *testing.T) {
	ext := ""
	if runtime.GOOS == "windows" {
		ext = ".exe"
	}
	cases := []struct {
		name string
		want string
		ok   bool
	}{
		{"createcode" + ext, "createcode" + ext, true},
		{fmt.Sprintf("createcode_0.0.4_%s_%s%s", runtime.GOOS, runtime.GOARCH, ext), "createcode" + ext, true},
		{"README.md", "", false},
		{"createcode-extra" + ext, "", false},
	}
	if runtime.GOOS != "windows" {
		cases = append(cases,
			struct {
				name string
				want string
				ok   bool
			}{"createcode_0.0.4_windows_amd64.exe", "", false},
			struct {
				name string
				want string
				ok   bool
			}{"createcode-desktop.exe", "", false},
			struct {
				name string
				want string
				ok   bool
			}{"createcode_0.0.4_" + runtime.GOOS + "_" + runtime.GOARCH + ".sha256", "", false},
		)
	}
	if runtime.GOOS == "windows" {
		cases = append(cases,
			struct {
				name string
				want string
				ok   bool
			}{"createcode-desktop.exe", "createcode-desktop.exe", true},
			struct {
				name string
				want string
				ok   bool
			}{"createcode-server.exe", "createcode-server.exe", true},
		)
	}
	for _, c := range cases {
		got, ok := binaryTarget(c.name)
		if ok != c.ok || got != c.want {
			t.Fatalf("binaryTarget(%q) = %q, %t; want %q, %t", c.name, got, ok, c.want, c.ok)
		}
	}
}

func TestGithubManifest(t *testing.T) {
	archive, sum := writeZip(t, map[string]string{
		fmt.Sprintf("createcode_0.0.4_%s_%s", runtime.GOOS, runtime.GOARCH): "new cli",
	})
	assets := serveFile(t, archive)
	sumFile := filepath.Join(t.TempDir(), "release.zip.sha256")
	if err := os.WriteFile(sumFile, []byte(sum+"  release.zip\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	sumServer := serveFile(t, sumFile)
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/repos/o/r/releases/latest" {
			http.NotFound(w, r)
			return
		}
		fmt.Fprintf(w, `{"tag_name":"v0.0.4","body":"notes","published_at":"2026-11-19T00:00:00Z","assets":[{"name":"createcode_v0.0.4_%s_%s.zip","browser_download_url":%q},{"name":"createcode_v0.0.4_%s_%s.zip.sha256","browser_download_url":%q}]}`,
			runtime.GOOS, runtime.GOARCH, assets.URL+"/release.zip", runtime.GOOS, runtime.GOARCH, sumServer.URL+"/release.zip.sha256")
	}))
	defer api.Close()
	res, err := Check(context.Background(), Options{
		CurrentVersion: "0.0.3",
		Repo:           "o/r",
		GitHubAPI:      api.URL,
		CachePath:      filepath.Join(t.TempDir(), "cache.json"),
		NoCache:        true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if !res.Configured || !res.UpdateAvailable || res.Latest != "v0.0.4" || res.Manifest == nil {
		t.Fatalf("result = %+v", res)
	}
	if res.Manifest.Sha256 != sum || res.Manifest.URL != assets.URL+"/release.zip" {
		t.Fatalf("manifest = %+v", res.Manifest)
	}
}

func TestGithubReleaseRequiresChecksum(t *testing.T) {
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, `{"tag_name":"v0.0.4","assets":[{"name":"createcode_v0.0.4_%s_%s.zip","browser_download_url":"https://example.test/r.zip"}]}`, runtime.GOOS, runtime.GOARCH)
	}))
	defer api.Close()
	_, err := Check(context.Background(), Options{
		CurrentVersion: "0.0.3",
		Repo:           "o/r",
		GitHubAPI:      api.URL,
		CachePath:      filepath.Join(t.TempDir(), "cache.json"),
		NoCache:        true,
	})
	if err == nil || !strings.Contains(err.Error(), "no sha256") {
		t.Fatalf("error = %v", err)
	}
}

func TestCheckNoCacheRefetches(t *testing.T) {
	version := "0.0.4"
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, `{"version":%q}`, version)
	}))
	defer ts.Close()
	cache := filepath.Join(t.TempDir(), "cache.json")
	opts := Options{CurrentVersion: "0.0.3", URL: ts.URL, CachePath: cache}
	if res, err := Check(context.Background(), opts); err != nil || res.Latest != "0.0.4" {
		t.Fatalf("first check = %+v, %v", res, err)
	}
	version = "0.0.5"
	res, err := Check(context.Background(), opts)
	if err != nil || res.Latest != "0.0.4" || !res.Cached {
		t.Fatalf("cached check = %+v, %v", res, err)
	}
	opts.NoCache = true
	res, err = Check(context.Background(), opts)
	if err != nil || res.Latest != "0.0.5" || res.Cached {
		t.Fatalf("forced check = %+v, %v", res, err)
	}
}
