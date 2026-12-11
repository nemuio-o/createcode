package update

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path"
	"runtime"
	"strings"
)

const defaultGitHubAPI = "https://api.github.com"

type githubAsset struct {
	Name               string `json:"name"`
	BrowserDownloadURL string `json:"browser_download_url"`
}

type githubRelease struct {
	TagName     string        `json:"tag_name"`
	Body        string        `json:"body"`
	PublishedAt string        `json:"published_at"`
	Assets      []githubAsset `json:"assets"`
}

// fetchGitHub resolves the latest release for repo into the same manifest
// shape used by CREATECODE_UPDATE_URL. It supports GoReleaser archives
// (createcode_<ver>_<os>_<arch>.tar.gz or .zip) as well as the legacy
// createcode_<ver>_windows_amd64.zip release layout.
func fetchGitHub(ctx context.Context, apiBase, repo string, client *http.Client) (Manifest, error) {
	apiBase = strings.TrimRight(strings.TrimSpace(apiBase), "/")
	if apiBase == "" {
		apiBase = defaultGitHubAPI
	}
	repo = strings.Trim(strings.TrimSpace(repo), "/")
	if repo == "" {
		return Manifest{}, errors.New("GitHub repository is not configured")
	}
	url := apiBase + "/repos/" + repo + "/releases/latest"
	data, err := fetchSmall(ctx, client, url, "application/vnd.github+json", 2<<20)
	if err != nil {
		if strings.Contains(err.Error(), "404") {
			return Manifest{}, fmt.Errorf("no published GitHub release for %s (publish a release or set CREATECODE_UPDATE_URL)", repo)
		}
		if strings.Contains(err.Error(), "403") {
			return Manifest{}, fmt.Errorf("GitHub update check failed (rate limit or access denied): %w", err)
		}
		return Manifest{}, err
	}
	var release githubRelease
	if err := json.Unmarshal(data, &release); err != nil {
		return Manifest{}, fmt.Errorf("invalid GitHub release response: %w", err)
	}
	tag := strings.TrimSpace(release.TagName)
	if tag == "" {
		return Manifest{}, errors.New("latest GitHub release has no tag")
	}

	var manifestAsset, checksumsAsset *githubAsset
	for i := range release.Assets {
		asset := &release.Assets[i]
		name := strings.TrimSpace(asset.Name)
		lower := strings.ToLower(name)
		switch {
		case strings.HasSuffix(lower, "_update.json") || lower == "update.json":
			manifestAsset = asset
		case strings.EqualFold(name, "checksums.txt"):
			checksumsAsset = asset
		}
	}
	archiveAsset := selectReleaseAsset(release.Assets, runtime.GOOS, runtime.GOARCH)

	manifest := Manifest{Version: tag, Notes: release.Body, PublishedAt: release.PublishedAt}
	if manifestAsset != nil {
		published, err := fetchSmall(ctx, client, manifestAsset.BrowserDownloadURL, "application/json", maxManifestBytes)
		if err != nil {
			return Manifest{}, fmt.Errorf("read release manifest: %w", err)
		}
		published = bytes.TrimPrefix(published, []byte{0xef, 0xbb, 0xbf})
		var parsed Manifest
		if err := json.Unmarshal(published, &parsed); err != nil {
			return Manifest{}, fmt.Errorf("invalid release manifest: %w", err)
		}
		if value := strings.TrimSpace(parsed.Version); value != "" {
			manifest.Version = value
		}
		if value := strings.TrimSpace(parsed.URL); value != "" {
			manifest.URL = value
		}
		if value := strings.TrimSpace(parsed.Sha256); value != "" {
			manifest.Sha256 = value
		}
		if value := strings.TrimSpace(parsed.Notes); value != "" {
			manifest.Notes = value
		}
		if value := strings.TrimSpace(parsed.PublishedAt); value != "" {
			manifest.PublishedAt = value
		}
	}
	if manifest.URL == "" && archiveAsset != nil {
		manifest.URL = archiveAsset.BrowserDownloadURL
	}
	if strings.TrimSpace(manifest.URL) == "" {
		return Manifest{}, fmt.Errorf("release %s has no %s/%s archive", tag, runtime.GOOS, runtime.GOARCH)
	}

	// Checksum source priority: a legacy *_update.json sha256, then the
	// checksums.txt line for the chosen archive, then a legacy <asset>.sha256.
	if manifest.Sha256 == "" {
		assetName := ""
		if archiveAsset != nil && strings.TrimSpace(manifest.URL) == strings.TrimSpace(archiveAsset.BrowserDownloadURL) {
			assetName = strings.TrimSpace(archiveAsset.Name)
		}
		if assetName == "" {
			assetName = archiveNameFromURL(manifest.URL)
		}
		if checksumsAsset != nil {
			text, err := fetchSmall(ctx, client, checksumsAsset.BrowserDownloadURL, "text/plain", 1<<20)
			if err != nil {
				return Manifest{}, fmt.Errorf("read release checksums: %w", err)
			}
			manifest.Sha256, err = checksumForAsset(string(text), assetName)
			if err != nil {
				return Manifest{}, err
			}
		} else {
			sumAsset := findChecksumAsset(release.Assets, assetName)
			if sumAsset == nil {
				return Manifest{}, fmt.Errorf("release %s has no sha256 checksum; refusing to update", tag)
			}
			text, err := fetchSmall(ctx, client, sumAsset.BrowserDownloadURL, "text/plain", 1<<20)
			if err != nil {
				return Manifest{}, fmt.Errorf("read release checksum: %w", err)
			}
			manifest.Sha256, err = parseChecksum(string(text))
			if err != nil {
				return Manifest{}, err
			}
		}
	}
	return manifest, nil
}

type assetCandidate struct {
	asset      *githubAsset
	preference int
}

// selectReleaseAsset picks the release archive for goos/goarch. It is a pure
// function so the platform matrix can be tested on any host.
//
// Exact GoReleaser names (createcode_<ver>_<goos>_<goarch>.tar.gz / .zip) are
// preferred. Legacy names that only carry an operating system (a single
// platform build) are accepted as a fallback. Desktop artifacts such as
// CreateCode_*, .deb, .rpm, .AppImage and *_setup.exe are ignored.
func selectReleaseAsset(assets []githubAsset, goos, goarch string) *githubAsset {
	var exact *assetCandidate
	var legacy *githubAsset
	for i := range assets {
		asset := &assets[i]
		name := strings.TrimSpace(asset.Name)
		// GoReleaser archives use a lowercase project name. This rejects the
		// capitalized desktop installers (CreateCode_*.zip/.exe).
		if !strings.HasPrefix(name, "createcode_") {
			continue
		}
		base, ok := archiveBase(name)
		if !ok {
			continue
		}
		if strings.HasSuffix(base, "_"+goos+"_"+goarch) {
			pref := archivePreference(name, goos)
			candidate := &assetCandidate{asset: asset, preference: pref}
			if exact == nil || candidate.preference > exact.preference ||
				(candidate.preference == exact.preference && name < exact.asset.Name) {
				exact = candidate
			}
			continue
		}
		if legacyArchiveMatch(base, goos, goarch) {
			if legacy == nil || name < legacy.Name {
				legacy = asset
			}
		}
	}
	if exact != nil {
		return exact.asset
	}
	return legacy
}

func archiveBase(name string) (string, bool) {
	lower := strings.ToLower(strings.TrimSpace(name))
	for _, suffix := range []string{".tar.gz", ".tgz", ".zip"} {
		if strings.HasSuffix(lower, suffix) {
			base := lower[:len(lower)-len(suffix)]
			if base == "" {
				return "", false
			}
			return base, true
		}
	}
	return "", false
}

func archivePreference(name, goos string) int {
	lower := strings.ToLower(name)
	switch {
	case goos == "windows" && strings.HasSuffix(lower, ".zip"):
		return 2
	case goos != "windows" && strings.HasSuffix(lower, ".tar.gz"):
		return 2
	case goos != "windows" && strings.HasSuffix(lower, ".tgz"):
		return 1
	case strings.HasSuffix(lower, ".zip"):
		// Legacy Windows-style zips are still accepted on other platforms.
		return 1
	default:
		return 0
	}
}

var knownArchTokens = map[string]bool{
	"amd64":    true,
	"arm64":    true,
	"386":      true,
	"arm":      true,
	"armv6":    true,
	"armv7":    true,
	"mips":     true,
	"mipsle":   true,
	"mips64":   true,
	"mips64le": true,
	"ppc64":    true,
	"ppc64le":  true,
	"riscv64":  true,
	"s390x":    true,
	"loong64":  true,
}

func legacyArchiveMatch(base, goos, goarch string) bool {
	if !hasPlatformTokenFor(base, goos) {
		return false
	}
	tokens := splitAssetTokens(base)
	for _, token := range tokens {
		if knownArchTokens[token] {
			return token == goarch
		}
	}
	// A legacy single-platform build may omit the architecture entirely.
	return true
}

func hasPlatformTokenFor(base, goos string) bool {
	return strings.HasSuffix(base, "_"+goos) ||
		strings.Contains(base, "_"+goos+"_") ||
		strings.Contains(base, "-"+goos+"-")
}

func splitAssetTokens(base string) []string {
	return strings.FieldsFunc(base, func(r rune) bool {
		return r == '_' || r == '-' || r == '.'
	})
}

func archiveNameFromURL(raw string) string {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return ""
	}
	base := path.Base(u.Path)
	if base == "." || base == "/" || base == "" {
		return ""
	}
	if decoded, err := url.PathUnescape(base); err == nil {
		base = decoded
	}
	return base
}

func findChecksumAsset(assets []githubAsset, assetName string) *githubAsset {
	if assetName == "" {
		return nil
	}
	want := strings.ToLower(assetName + ".sha256")
	for i := range assets {
		if strings.ToLower(strings.TrimSpace(assets[i].Name)) == want {
			return &assets[i]
		}
	}
	return nil
}

// checksumForAsset extracts the sha256 for asset from a sha256sum-style
// checksums.txt. Filename matching is case-sensitive; duplicate entries with
// different digests are rejected.
func checksumForAsset(text, asset string) (string, error) {
	if asset == "" {
		return "", errors.New("update archive has no filename; cannot match a checksum")
	}
	sums := make(map[string]string)
	for _, line := range strings.Split(text, "\n") {
		sum, name, ok := parseChecksumLine(line)
		if !ok {
			continue
		}
		previous, exists := sums[name]
		if exists && !strings.EqualFold(previous, sum) {
			return "", fmt.Errorf("checksums.txt has conflicting entries for %s", name)
		}
		sums[name] = sum
	}
	sum, ok := sums[asset]
	if !ok {
		return "", fmt.Errorf("checksums.txt does not list %s; refusing to update", asset)
	}
	return sum, nil
}

func parseChecksumLine(line string) (string, string, bool) {
	line = strings.TrimPrefix(line, "\ufeff")
	line = strings.TrimRight(line, "\r")
	if len(line) < 66 {
		return "", "", false
	}
	sum := line[:64]
	if !isSHA256Hex(sum) {
		return "", "", false
	}
	rest := line[64:]
	if rest[0] != ' ' && rest[0] != '\t' {
		return "", "", false
	}
	rest = strings.TrimLeft(rest, " \t")
	rest = strings.TrimPrefix(rest, "*")
	rest = strings.TrimSpace(rest)
	if rest == "" {
		return "", "", false
	}
	return strings.ToLower(sum), rest, true
}

func isSHA256Hex(value string) bool {
	if len(value) != 64 {
		return false
	}
	for _, c := range value {
		switch {
		case c >= '0' && c <= '9':
		case c >= 'a' && c <= 'f':
		case c >= 'A' && c <= 'F':
		default:
			return false
		}
	}
	return true
}

func fetchSmall(ctx context.Context, client *http.Client, rawURL, accept string, limit int64) ([]byte, error) {
	if client == nil {
		client = &http.Client{Timeout: defaultTimeout}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "createcode-updater")
	if accept != "" {
		req.Header.Set("Accept", accept)
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("update request failed: %s", resp.Status)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, fmt.Errorf("update response exceeds %d bytes", limit)
	}
	return data, nil
}
