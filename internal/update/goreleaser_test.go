package update

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func testAssets(names ...string) []githubAsset {
	assets := make([]githubAsset, 0, len(names))
	for _, name := range names {
		assets = append(assets, githubAsset{
			Name:               name,
			BrowserDownloadURL: "https://example.test/" + name,
		})
	}
	return assets
}

func TestSelectReleaseAsset(t *testing.T) {
	assets := testAssets(
		"createcode_1.2.3_linux_amd64.tar.gz",
		"createcode_1.2.3_linux_amd64.tgz",
		"createcode_1.2.3_linux_arm64.tar.gz",
		"createcode_1.2.3_darwin_amd64.tar.gz",
		"createcode_1.2.3_darwin_arm64.tar.gz",
		"createcode_1.2.3_windows_amd64.zip",
		"createcode_1.2.3_windows_amd64.tar.gz",
		"createcode_1.2.3_windows_arm64.zip",
		"CreateCode_1.2.3_windows_amd64.zip",
		"CreateCode_1.2.3_windows_amd64_setup.exe",
		"createcode_1.2.3_amd64.deb",
		"createcode_1.2.3_x86_64.rpm",
		"CreateCode-1.2.3.AppImage",
		"checksums.txt",
		"desktop-checksums.txt",
	)
	cases := []struct {
		name   string
		goos   string
		goarch string
		want   string
	}{
		{"linux amd64", "linux", "amd64", "createcode_1.2.3_linux_amd64.tar.gz"},
		{"linux arm64", "linux", "arm64", "createcode_1.2.3_linux_arm64.tar.gz"},
		{"darwin amd64", "darwin", "amd64", "createcode_1.2.3_darwin_amd64.tar.gz"},
		{"darwin arm64", "darwin", "arm64", "createcode_1.2.3_darwin_arm64.tar.gz"},
		{"windows amd64 prefers zip", "windows", "amd64", "createcode_1.2.3_windows_amd64.zip"},
		{"windows arm64", "windows", "arm64", "createcode_1.2.3_windows_arm64.zip"},
		{"wrong arch is not selected", "linux", "ppc64le", ""},
		{"desktop builds are ignored", "windows", "386", ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := selectReleaseAsset(assets, c.goos, c.goarch)
			gotName := ""
			if got != nil {
				gotName = got.Name
			}
			if gotName != c.want {
				t.Fatalf("selectReleaseAsset(_, %s, %s) = %q, want %q", c.goos, c.goarch, gotName, c.want)
			}
		})
	}
}

func TestSelectReleaseAssetLegacy(t *testing.T) {
	cases := []struct {
		name   string
		assets []githubAsset
		goos   string
		goarch string
		want   string
	}{
		{
			name:   "legacy windows zip",
			assets: testAssets("createcode_v1.2.3_windows_amd64.zip", "createcode_v1.2.3_windows_amd64.zip.sha256"),
			goos:   "windows",
			goarch: "amd64",
			want:   "createcode_v1.2.3_windows_amd64.zip",
		},
		{
			name:   "legacy zip on unix",
			assets: testAssets("createcode_v1.2.3_linux_amd64.zip"),
			goos:   "linux",
			goarch: "amd64",
			want:   "createcode_v1.2.3_linux_amd64.zip",
		},
		{
			name:   "single platform archive without arch",
			assets: testAssets("createcode_1.2.3_linux.tar.gz"),
			goos:   "linux",
			goarch: "amd64",
			want:   "createcode_1.2.3_linux.tar.gz",
		},
		{
			name:   "wrong architecture is not a legacy fallback",
			assets: testAssets("createcode_1.2.3_linux_arm64.tar.gz"),
			goos:   "linux",
			goarch: "amd64",
			want:   "",
		},
		{
			name:   "capitalized desktop archive is ignored",
			assets: testAssets("CreateCode_1.2.3_windows_amd64.zip"),
			goos:   "windows",
			goarch: "amd64",
			want:   "",
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := selectReleaseAsset(c.assets, c.goos, c.goarch)
			gotName := ""
			if got != nil {
				gotName = got.Name
			}
			if gotName != c.want {
				t.Fatalf("selectReleaseAsset = %q, want %q", gotName, c.want)
			}
		})
	}
}

func TestChecksumForAsset(t *testing.T) {
	a := strings.Repeat("a", 64)
	b := strings.Repeat("b", 64)
	cases := []struct {
		name    string
		text    string
		asset   string
		want    string
		wantErr string
	}{
		{
			name:  "two spaces",
			text:  a + "  createcode_1.2.3_linux_amd64.tar.gz\n",
			asset: "createcode_1.2.3_linux_amd64.tar.gz",
			want:  a,
		},
		{
			name:  "one space",
			text:  a + " createcode_1.2.3_linux_amd64.tar.gz\n",
			asset: "createcode_1.2.3_linux_amd64.tar.gz",
			want:  a,
		},
		{
			name:  "binary marker",
			text:  a + " *createcode_1.2.3_linux_amd64.tar.gz\n",
			asset: "createcode_1.2.3_linux_amd64.tar.gz",
			want:  a,
		},
		{
			name:  "picks the matching line",
			text:  b + "  other.zip\n" + a + "  chosen.zip\n",
			asset: "chosen.zip",
			want:  a,
		},
		{
			name:    "missing asset",
			text:    b + "  other.zip\n",
			asset:   "chosen.zip",
			wantErr: "refusing to update",
		},
		{
			name:    "conflicting duplicate",
			text:    a + "  chosen.zip\n" + b + "  chosen.zip\n",
			asset:   "chosen.zip",
			wantErr: "conflicting",
		},
		{
			name:    "filename match is case sensitive",
			text:    a + "  CHOSEN.zip\n",
			asset:   "chosen.zip",
			wantErr: "refusing to update",
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := checksumForAsset(c.text, c.asset)
			if c.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), c.wantErr) {
					t.Fatalf("error = %v, want %q", err, c.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if got != c.want {
				t.Fatalf("checksum = %q, want %q", got, c.want)
			}
		})
	}
}

func serveText(t *testing.T, text string) *httptest.Server {
	t.Helper()
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, text)
	}))
	t.Cleanup(ts.Close)
	return ts
}

func serveRelease(t *testing.T, tag string, assets []githubAsset) *httptest.Server {
	t.Helper()
	payload, err := json.Marshal(githubRelease{TagName: tag, Assets: assets})
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/repos/o/r/releases/latest" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(payload)
	}))
	t.Cleanup(ts.Close)
	return ts
}

func hostArchiveName(version string) string {
	ext := ".zip"
	if runtime.GOOS != "windows" {
		ext = ".tar.gz"
	}
	return fmt.Sprintf("createcode_%s_%s_%s%s", version, runtime.GOOS, runtime.GOARCH, ext)
}

func TestFetchGitHubGoReleaser(t *testing.T) {
	chosen := hostArchiveName("1.2.3")
	sum := strings.Repeat("a", 64)
	checksums := serveText(t, sum+"  "+chosen+"\n")
	assets := testAssets(
		"createcode_1.2.3_linux_amd64.tar.gz",
		"createcode_1.2.3_linux_arm64.tar.gz",
		"createcode_1.2.3_windows_amd64.zip",
		"createcode_1.2.3_windows_arm64.zip",
	)
	assets = append(assets,
		githubAsset{Name: "checksums.txt", BrowserDownloadURL: checksums.URL + "/checksums.txt"},
		githubAsset{Name: "desktop-checksums.txt", BrowserDownloadURL: "https://example.test/desktop-checksums.txt"},
	)
	// Ensure the archive selected on this host is present.
	found := false
	assetURL := "https://example.test/" + chosen
	for _, asset := range assets {
		if asset.Name == chosen {
			found = true
		}
	}
	if !found {
		assets = append(assets, githubAsset{Name: chosen, BrowserDownloadURL: assetURL})
	}
	api := serveRelease(t, "v1.2.3", assets)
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
	if res.Manifest == nil {
		t.Fatalf("manifest is nil: %+v", res)
	}
	if res.Manifest.URL != assetURL {
		t.Fatalf("url = %q, want %q", res.Manifest.URL, assetURL)
	}
	if res.Manifest.Sha256 != sum {
		t.Fatalf("sha256 = %q, want %q", res.Manifest.Sha256, sum)
	}
	if !res.UpdateAvailable || res.Latest != "v1.2.3" {
		t.Fatalf("result = %+v", res)
	}
}

func TestFetchGitHubChecksumsMissingAsset(t *testing.T) {
	chosen := hostArchiveName("1.2.3")
	other := strings.Repeat("b", 64)
	checksums := serveText(t, other+"  createcode_9.9.9_plan9_amd64.tar.gz\n")
	assets := []githubAsset{
		{Name: chosen, BrowserDownloadURL: "https://example.test/" + chosen},
		{Name: chosen + ".sha256", BrowserDownloadURL: "https://example.test/" + chosen + ".sha256"},
		{Name: "checksums.txt", BrowserDownloadURL: checksums.URL + "/checksums.txt"},
	}
	api := serveRelease(t, "v1.2.3", assets)
	_, err := Check(context.Background(), Options{
		CurrentVersion: "0.0.3",
		Repo:           "o/r",
		GitHubAPI:      api.URL,
		CachePath:      filepath.Join(t.TempDir(), "cache.json"),
		NoCache:        true,
	})
	if err == nil || !strings.Contains(err.Error(), "refusing to update") {
		t.Fatalf("error = %v", err)
	}
}

func TestFetchGitHubChecksumsConflicting(t *testing.T) {
	chosen := hostArchiveName("1.2.3")
	a := strings.Repeat("a", 64)
	b := strings.Repeat("b", 64)
	checksums := serveText(t, a+"  "+chosen+"\n"+b+"  "+chosen+"\n")
	assets := []githubAsset{
		{Name: chosen, BrowserDownloadURL: "https://example.test/" + chosen},
		{Name: "checksums.txt", BrowserDownloadURL: checksums.URL + "/checksums.txt"},
	}
	api := serveRelease(t, "v1.2.3", assets)
	_, err := Check(context.Background(), Options{
		CurrentVersion: "0.0.3",
		Repo:           "o/r",
		GitHubAPI:      api.URL,
		CachePath:      filepath.Join(t.TempDir(), "cache.json"),
		NoCache:        true,
	})
	if err == nil || !strings.Contains(err.Error(), "conflicting") {
		t.Fatalf("error = %v", err)
	}
}

func TestFetchGitHubLegacyUpdateJSON(t *testing.T) {
	sum := strings.Repeat("d", 64)
	legacyURL := "https://example.test/legacy.zip"
	manifest := serveText(t, fmt.Sprintf(`{"version":"v0.0.4","url":%q,"sha256":%q}`, legacyURL, sum))
	legacyAsset := fmt.Sprintf("createcode_v0.0.4_%s_%s.zip", runtime.GOOS, runtime.GOARCH)
	assets := []githubAsset{
		{Name: legacyAsset, BrowserDownloadURL: "https://example.test/" + legacyAsset},
		{Name: "createcode_v0.0.4_update.json", BrowserDownloadURL: manifest.URL + "/update.json"},
	}
	api := serveRelease(t, "v0.0.4", assets)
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
	if res.Manifest == nil || res.Manifest.URL != legacyURL || res.Manifest.Sha256 != sum {
		t.Fatalf("manifest = %+v", res.Manifest)
	}
}

func TestArchiveFormat(t *testing.T) {
	cases := []struct {
		url    string
		kind   archiveKind
		suffix string
		ok     bool
	}{
		{"https://example.test/createcode_1.2.3_linux_amd64.tar.gz", archiveTarGz, ".tar.gz", true},
		{"https://example.test/createcode_1.2.3_linux_amd64.tgz", archiveTarGz, ".tgz", true},
		{"https://example.test/createcode_1.2.3_windows_amd64.zip", archiveZip, ".zip", true},
		{"https://example.test/createcode_1.2.3_windows_amd64.zip?token=x", archiveZip, ".zip", true},
		{"https://example.test/createcode_1.2.3_windows_amd64.exe", 0, "", false},
	}
	for _, c := range cases {
		kind, suffix, err := archiveFormat(c.url)
		if c.ok {
			if err != nil || kind != c.kind || suffix != c.suffix {
				t.Fatalf("archiveFormat(%q) = %v, %q, %v", c.url, kind, suffix, err)
			}
			continue
		}
		if err == nil {
			t.Fatalf("archiveFormat(%q) succeeded, want an error", c.url)
		}
	}
}
