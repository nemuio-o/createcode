package update

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	envURL           = "CREATECODE_UPDATE_URL"
	envTTL           = "CREATECODE_UPDATE_TTL_HOURS"
	defaultTTL       = 24 * time.Hour
	defaultTimeout   = 10 * time.Second
	maxManifestBytes = 1 << 20
)

type Manifest struct {
	Version     string `json:"version"`
	URL         string `json:"url"`
	Notes       string `json:"notes"`
	PublishedAt string `json:"publishedAt"`
	Sha256      string `json:"sha256"`
}

type Result struct {
	Configured      bool      `json:"configured"`
	Current         string    `json:"current"`
	Latest          string    `json:"latest"`
	UpdateAvailable bool      `json:"updateAvailable"`
	Incomparable    bool      `json:"incomparable"`
	Cached          bool      `json:"cached"`
	Manifest        *Manifest `json:"manifest,omitempty"`
}

type Options struct {
	CurrentVersion string
	URL            string
	Repo           string
	GitHubAPI      string
	CachePath      string
	TTL            time.Duration
	Timeout        time.Duration
	NoCache        bool
	Now            func() time.Time
}

type cacheRecord struct {
	URL       string    `json:"url"`
	Manifest  Manifest  `json:"manifest"`
	FetchedAt time.Time `json:"fetchedAt"`
}

var ErrIncomparable = errors.New("version is not comparable")

var checkMu sync.Mutex

func Check(ctx context.Context, opts Options) (Result, error) {
	checkMu.Lock()
	defer checkMu.Unlock()
	current := strings.TrimSpace(opts.CurrentVersion)
	rawURL := strings.TrimSpace(opts.URL)
	if rawURL == "" {
		rawURL = strings.TrimSpace(os.Getenv(envURL))
	}
	repo := strings.TrimSpace(opts.Repo)
	if repo == "" {
		repo = strings.TrimSpace(os.Getenv("CREATECODE_UPDATE_REPO"))
	}
	source := rawURL
	if source == "" && repo != "" {
		source = githubSource(opts.GitHubAPI, repo)
	}
	if source == "" {
		return Result{Current: current}, nil
	}
	now := time.Now
	if opts.Now != nil {
		now = opts.Now
	}
	path := cachePath(opts.CachePath)
	record, ok := readCache(path, source)
	if opts.NoCache {
		ok = false
	}
	age := now().Sub(record.FetchedAt)
	if age < 0 {
		age = 0
	}
	if ok && age < ttl(opts) {
		return evaluate(current, record.Manifest, true), nil
	}
	var manifest Manifest
	var err error
	if rawURL != "" {
		manifest, err = fetch(ctx, rawURL, timeout(opts))
	} else {
		client := &http.Client{Timeout: timeout(opts)}
		manifest, err = fetchGitHub(ctx, opts.GitHubAPI, repo, client)
	}
	if err != nil {
		if ok {
			return evaluate(current, record.Manifest, true), nil
		}
		return Result{}, err
	}
	_ = writeCache(path, source, manifest, now())
	return evaluate(current, manifest, false), nil
}

func githubSource(apiBase, repo string) string {
	apiBase = strings.TrimRight(strings.TrimSpace(apiBase), "/")
	if apiBase == "" {
		apiBase = defaultGitHubAPI
	}
	return "github:" + apiBase + "#" + repo
}

func evaluate(current string, manifest Manifest, cached bool) Result {
	res := Result{
		Configured: true,
		Current:    current,
		Latest:     manifest.Version,
		Cached:     cached,
		Manifest:   &manifest,
	}
	newer, err := IsNewer(current, manifest.Version)
	if err != nil {
		res.Incomparable = true
	} else {
		res.UpdateAvailable = newer
	}
	return res
}

func cachePath(override string) string {
	if p := strings.TrimSpace(override); p != "" {
		return p
	}
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return ""
	}
	return filepath.Join(home, ".createcode", "update-cache.json")
}

func ttl(opts Options) time.Duration {
	if opts.TTL > 0 {
		return opts.TTL
	}
	raw := strings.TrimSpace(os.Getenv(envTTL))
	if raw == "" {
		return defaultTTL
	}
	hours, err := strconv.Atoi(raw)
	if err != nil || hours < 0 || int64(hours) > int64(1<<62)/int64(time.Hour) {
		return defaultTTL
	}
	return time.Duration(hours) * time.Hour
}

func timeout(opts Options) time.Duration {
	if opts.Timeout > 0 {
		return opts.Timeout
	}
	return defaultTimeout
}

func fetch(ctx context.Context, rawURL string, wait time.Duration) (Manifest, error) {
	ctx, cancel := context.WithTimeout(ctx, wait)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return Manifest{}, fmt.Errorf("update check failed: %w", err)
	}
	req.Header.Set("Accept", "application/json")
	client := &http.Client{Timeout: wait}
	resp, err := client.Do(req)
	if err != nil {
		return Manifest{}, fmt.Errorf("update check failed: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return Manifest{}, fmt.Errorf("update check failed: %s", resp.Status)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxManifestBytes+1))
	if err != nil {
		return Manifest{}, fmt.Errorf("update check failed: %w", err)
	}
	if len(data) > maxManifestBytes {
		return Manifest{}, fmt.Errorf("update manifest exceeds %d bytes", maxManifestBytes)
	}
	data = bytes.TrimPrefix(data, []byte{0xef, 0xbb, 0xbf})
	var manifest Manifest
	if err := json.Unmarshal(data, &manifest); err != nil {
		return Manifest{}, fmt.Errorf("invalid update manifest: %w", err)
	}
	manifest.Version = strings.TrimSpace(manifest.Version)
	if manifest.Version == "" {
		return Manifest{}, errors.New("invalid update manifest: version is required")
	}
	return manifest, nil
}

func readCache(path, rawURL string) (cacheRecord, bool) {
	if path == "" {
		return cacheRecord{}, false
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return cacheRecord{}, false
	}
	data = bytes.TrimPrefix(data, []byte{0xef, 0xbb, 0xbf})
	var record cacheRecord
	if err := json.Unmarshal(data, &record); err != nil {
		return cacheRecord{}, false
	}
	if strings.TrimSpace(record.URL) != rawURL {
		return cacheRecord{}, false
	}
	if strings.TrimSpace(record.Manifest.Version) == "" || record.FetchedAt.IsZero() {
		return cacheRecord{}, false
	}
	return record, true
}

func writeCache(path, rawURL string, manifest Manifest, at time.Time) error {
	if path == "" {
		return nil
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	data, err := json.Marshal(cacheRecord{URL: rawURL, Manifest: manifest, FetchedAt: at.UTC()})
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".update-cache-*")
	if err != nil {
		return err
	}
	name := tmp.Name()
	defer os.Remove(name)
	if _, err := tmp.Write(append(data, '\n')); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(name, path)
}

type semver struct {
	nums   [3]int
	pre    string
	hasPre bool
}

func Compare(a, b string) (int, error) {
	av, ok := parse(a)
	if !ok {
		return 0, fmt.Errorf("%w: %q", ErrIncomparable, a)
	}
	bv, ok := parse(b)
	if !ok {
		return 0, fmt.Errorf("%w: %q", ErrIncomparable, b)
	}
	for i := range av.nums {
		if av.nums[i] != bv.nums[i] {
			if av.nums[i] < bv.nums[i] {
				return -1, nil
			}
			return 1, nil
		}
	}
	switch {
	case !av.hasPre && !bv.hasPre:
		return 0, nil
	case !av.hasPre:
		return 1, nil
	case !bv.hasPre:
		return -1, nil
	}
	return comparePrerelease(av.pre, bv.pre), nil
}

func IsNewer(current, candidate string) (bool, error) {
	n, err := Compare(candidate, current)
	return n > 0, err
}

func parse(raw string) (semver, bool) {
	s := strings.TrimSpace(raw)
	s = strings.TrimPrefix(s, "v")
	if s == "" || strings.EqualFold(s, "0.0.0-test") {
		return semver{}, false
	}
	if i := strings.IndexByte(s, '+'); i >= 0 {
		s = s[:i]
	}
	var out semver
	if i := strings.IndexByte(s, '-'); i >= 0 {
		out.pre = s[i+1:]
		out.hasPre = true
		s = s[:i]
		if out.pre == "" {
			return semver{}, false
		}
	}
	parts := strings.Split(s, ".")
	if len(parts) != 3 {
		return semver{}, false
	}
	for i, part := range parts {
		if !isDigits(part) {
			return semver{}, false
		}
		n, err := strconv.Atoi(part)
		if err != nil {
			return semver{}, false
		}
		out.nums[i] = n
	}
	return out, true
}

func isDigits(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

func comparePrerelease(a, b string) int {
	as := strings.Split(a, ".")
	bs := strings.Split(b, ".")
	n := len(as)
	if len(bs) < n {
		n = len(bs)
	}
	for i := 0; i < n; i++ {
		if as[i] == bs[i] {
			continue
		}
		aNum, aDigits := prereleaseNumber(as[i])
		bNum, bDigits := prereleaseNumber(bs[i])
		switch {
		case aDigits && bDigits:
			if aNum < bNum {
				return -1
			}
			return 1
		case aDigits:
			return -1
		case bDigits:
			return 1
		case as[i] < bs[i]:
			return -1
		default:
			return 1
		}
	}
	switch {
	case len(as) < len(bs):
		return -1
	case len(as) > len(bs):
		return 1
	default:
		return 0
	}
}

func prereleaseNumber(s string) (int, bool) {
	if !isDigits(s) {
		return 0, false
	}
	n, err := strconv.Atoi(s)
	if err != nil {
		return 0, false
	}
	return n, true
}
