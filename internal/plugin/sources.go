package plugin

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	pathpkg "path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	sourcesDirName            = ".sources"
	installedRecordsFileName  = "installed.json"
	marketplaceJSONPath       = "/.claude-plugin/marketplace.json"
	marketplaceMaxPlugins     = 2000
	marketplaceJSONTimeout    = 20 * time.Second
	marketplaceArchiveTimeout = 120 * time.Second
	pluginNamesLimit          = 100
	installedLockName         = ".install"
	marketplaceRedirectMax    = 10
)

var (
	marketplaceJSONMaxBytes    int64 = 4 << 20
	marketplaceArchiveMaxBytes int64 = 100 << 20
	marketplaceExtractMaxBytes int64 = 200 << 20
	marketplaceExtractMaxFiles       = 20000
)

// Base URLs are package variables so tests can point them at httptest servers.
var (
	SourceRawBaseURL      = "https://raw.githubusercontent.com"
	SourceCodeloadBaseURL = "https://codeload.github.com"
)

var (
	ownerPattern = regexp.MustCompile(`^[A-Za-z0-9-]{1,39}$`)
	repoPattern  = regexp.MustCompile(`^[A-Za-z0-9._-]{1,100}$`)
	pluginNameRE = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,99}$`)
	sourceIDRE   = regexp.MustCompile(`^[a-z0-9._~-]+$`)
	sourceMu     sync.Mutex
)

var (
	ErrInvalidRepo            = errors.New("invalid GitHub repository")
	ErrSourceNotFound         = errors.New("plugin source not found")
	ErrSourceExists           = errors.New("plugin source already exists")
	ErrMarketplaceNotFound    = errors.New("no marketplace")
	ErrMarketplaceUnreachable = errors.New("marketplace unreachable")
	ErrMarketplaceUnreadable  = errors.New("marketplace unreadable")
	ErrPluginNotInSource      = errors.New("plugin not found in source")
	ErrPluginNotInstallable   = errors.New("plugin is not installable")
	ErrPluginNameClash        = errors.New("plugin name already in use")
	ErrPluginNotInstalled     = errors.New("plugin not installed")
	ErrArchiveUnreachable     = errors.New("archive unreachable")
	ErrArchiveInvalid         = errors.New("archive invalid")
)

type PluginSourceSpec struct {
	Repo string `json:"repo"`
	Ref  string `json:"ref,omitempty"`
	SHA  string `json:"sha,omitempty"`
	Path string `json:"path,omitempty"`
}

type MarketplacePlugin struct {
	Name        string            `json:"name"`
	Description string            `json:"description"`
	Category    string            `json:"category"`
	Author      string            `json:"author"`
	Version     string            `json:"version"`
	Homepage    string            `json:"homepage,omitempty"`
	Installable bool              `json:"installable"`
	Reason      string            `json:"reason,omitempty"`
	Spec        *PluginSourceSpec `json:"spec,omitempty"`
}

type MarketplaceSource struct {
	ID        string              `json:"id"`
	Repo      string              `json:"repo"`
	Name      string              `json:"name"`
	Owner     string              `json:"owner"`
	UpdatedAt time.Time           `json:"updatedAt"`
	Plugins   []MarketplacePlugin `json:"plugins"`
}

type installedRecord struct {
	Plugin string `json:"plugin"`
	Source string `json:"source"`
}

type installedDoc struct {
	Plugins []installedRecord `json:"plugins"`
}

func ParseGitHubRepo(raw string) (owner, repo, display string, err error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "", "", "", fmt.Errorf("%w: repository is required", ErrInvalidRepo)
	}
	if strings.Contains(s, "://") {
		u, parseErr := url.Parse(s)
		if parseErr != nil {
			return "", "", "", fmt.Errorf("%w: invalid URL", ErrInvalidRepo)
		}
		if !strings.EqualFold(u.Scheme, "https") {
			return "", "", "", fmt.Errorf("%w: only https github.com is supported", ErrInvalidRepo)
		}
		if !strings.EqualFold(u.Hostname(), "github.com") || !strings.EqualFold(u.Host, "github.com") || u.User != nil {
			return "", "", "", fmt.Errorf("%w: unsupported host", ErrInvalidRepo)
		}
		if u.RawQuery != "" || u.Fragment != "" {
			return "", "", "", fmt.Errorf("%w: URL must not have query or fragment", ErrInvalidRepo)
		}
		s = strings.TrimPrefix(u.Path, "/")
	} else if strings.HasPrefix(s, "/") || strings.Contains(s, "\\") || strings.ContainsAny(s, "?#") {
		return "", "", "", fmt.Errorf("%w: invalid repository", ErrInvalidRepo)
	}
	s = strings.TrimRight(s, "/")
	if len(s) >= 4 && strings.EqualFold(s[len(s)-4:], ".git") {
		s = s[:len(s)-4]
	}
	s = strings.TrimRight(s, "/")
	parts := strings.Split(s, "/")
	if len(parts) != 2 {
		return "", "", "", fmt.Errorf("%w: expected owner/repo", ErrInvalidRepo)
	}
	owner, repo = parts[0], parts[1]
	if !ownerPattern.MatchString(owner) {
		return "", "", "", fmt.Errorf("%w: invalid owner", ErrInvalidRepo)
	}
	if !repoPattern.MatchString(repo) || repo == "." || repo == ".." {
		return "", "", "", fmt.Errorf("%w: invalid repository name", ErrInvalidRepo)
	}
	return owner, repo, owner + "/" + repo, nil
}

func SourceID(owner, repo string) string {
	return strings.ToLower(owner) + "~" + strings.ToLower(repo)
}

func validateSourceID(id string) error {
	if id == "" || id == "." || id == ".." || !sourceIDRE.MatchString(id) || !strings.Contains(id, "~") {
		return ErrSourceNotFound
	}
	return nil
}

type authorValue string

func (a *authorValue) UnmarshalJSON(data []byte) error {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 || string(trimmed) == "null" {
		*a = ""
		return nil
	}
	if trimmed[0] == '"' {
		var s string
		if err := json.Unmarshal(trimmed, &s); err != nil {
			return err
		}
		*a = authorValue(s)
		return nil
	}
	var obj struct {
		Name string `json:"name"`
	}
	if err := json.Unmarshal(trimmed, &obj); err != nil {
		return err
	}
	*a = authorValue(obj.Name)
	return nil
}

type marketplaceDoc struct {
	Name  string `json:"name"`
	Owner struct {
		Name string `json:"name"`
	} `json:"owner"`
	Metadata struct {
		PluginRoot string `json:"pluginRoot"`
	} `json:"metadata"`
	Plugins []json.RawMessage `json:"plugins"`
}

type marketplaceEntryRaw struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	Version     string          `json:"version"`
	Category    string          `json:"category"`
	Author      authorValue     `json:"author"`
	Homepage    string          `json:"homepage"`
	Source      json.RawMessage `json:"source"`
}

func validPluginName(name string) bool {
	if !pluginNameRE.MatchString(name) {
		return false
	}
	if strings.EqualFold(name, "catalog") {
		return false
	}
	return true
}

func lenientEntryName(raw json.RawMessage) string {
	var m map[string]any
	if json.Unmarshal(raw, &m) != nil {
		return ""
	}
	if v, ok := m["name"].(string); ok {
		return strings.TrimSpace(v)
	}
	return ""
}

func cleanHomepage(h string) string {
	h = strings.TrimSpace(h)
	if h == "" {
		return ""
	}
	u, err := url.Parse(h)
	if err != nil || !strings.EqualFold(u.Scheme, "https") || u.Host == "" {
		return ""
	}
	return h
}

func cleanSubpath(raw string, allowRoot bool) (string, error) {
	s := strings.ReplaceAll(strings.TrimSpace(raw), "\\", "/")
	if s == "" {
		if allowRoot {
			return "", nil
		}
		return "", errors.New("missing path")
	}
	if strings.HasPrefix(s, "/") || strings.ContainsRune(s, 0) || strings.ContainsRune(s, ':') {
		return "", errors.New("unsafe path")
	}
	for _, part := range strings.Split(s, "/") {
		if part == ".." {
			return "", errors.New("unsafe path")
		}
	}
	cleaned := pathpkg.Clean(s)
	if cleaned == ".." || strings.HasPrefix(cleaned, "../") || strings.HasPrefix(cleaned, "/") {
		return "", errors.New("unsafe path")
	}
	if cleaned == "." {
		if allowRoot {
			return "", nil
		}
		return "", errors.New("missing path")
	}
	return cleaned, nil
}

func resolveStringSource(raw, pluginRoot string) (string, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "", errors.New("missing source path")
	}
	if !strings.HasPrefix(s, "./") && strings.TrimSpace(pluginRoot) != "" {
		s = strings.TrimRight(strings.TrimSpace(pluginRoot), "/") + "/" + s
	}
	return cleanSubpath(s, true)
}

func cleanRefSHA(ref, sha string) (string, string, error) {
	ref = strings.TrimSpace(ref)
	sha = strings.TrimSpace(sha)
	for _, v := range []string{ref, sha} {
		if v == "" {
			continue
		}
		if strings.Contains(v, "..") || strings.HasPrefix(v, "/") || strings.Contains(v, "\\") {
			return "", "", errors.New("unsafe ref")
		}
		for _, r := range v {
			if r <= ' ' || r == 0x7f {
				return "", "", errors.New("unsafe ref")
			}
		}
	}
	return ref, sha, nil
}

func resolvePluginSource(raw json.RawMessage, owner, repo, pluginRoot string) (*PluginSourceSpec, bool, string) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || string(trimmed) == "null" {
		return nil, false, "missing source"
	}
	if trimmed[0] == '"' {
		var s string
		if err := json.Unmarshal(trimmed, &s); err != nil {
			return nil, false, "invalid source"
		}
		p, err := resolveStringSource(s, pluginRoot)
		if err != nil {
			return nil, false, err.Error()
		}
		return &PluginSourceSpec{Repo: owner + "/" + repo, Path: p}, true, ""
	}
	if trimmed[0] != '{' {
		return nil, false, "invalid source"
	}
	var obj struct {
		Source string `json:"source"`
		Repo   string `json:"repo"`
		URL    string `json:"url"`
		Path   string `json:"path"`
		Ref    string `json:"ref"`
		SHA    string `json:"sha"`
	}
	if err := json.Unmarshal(trimmed, &obj); err != nil {
		return nil, false, "invalid source"
	}
	kind := strings.ToLower(strings.TrimSpace(obj.Source))
	switch kind {
	case "github":
		o, r, _, err := ParseGitHubRepo(obj.Repo)
		if err != nil {
			return nil, false, shortRepoReason(err)
		}
		ref, sha, err := cleanRefSHA(obj.Ref, obj.SHA)
		if err != nil {
			return nil, false, err.Error()
		}
		return &PluginSourceSpec{Repo: o + "/" + r, Ref: ref, SHA: sha}, true, ""
	case "url":
		rawURL := strings.TrimSpace(obj.URL)
		if !strings.HasPrefix(strings.ToLower(rawURL), "https://") {
			return nil, false, "unsupported source url"
		}
		o, r, _, err := ParseGitHubRepo(rawURL)
		if err != nil {
			return nil, false, shortRepoReason(err)
		}
		ref, sha, err := cleanRefSHA(obj.Ref, obj.SHA)
		if err != nil {
			return nil, false, err.Error()
		}
		return &PluginSourceSpec{Repo: o + "/" + r, Ref: ref, SHA: sha}, true, ""
	case "git-subdir":
		o, r, _, err := ParseGitHubRepo(obj.URL)
		if err != nil {
			return nil, false, shortRepoReason(err)
		}
		sub := strings.TrimSpace(obj.Path)
		if sub == "" {
			return nil, false, "missing path"
		}
		p, err := cleanSubpath(sub, false)
		if err != nil {
			return nil, false, err.Error()
		}
		ref, sha, err := cleanRefSHA(obj.Ref, obj.SHA)
		if err != nil {
			return nil, false, err.Error()
		}
		return &PluginSourceSpec{Repo: o + "/" + r, Ref: ref, SHA: sha, Path: p}, true, ""
	case "":
		return nil, false, "invalid source"
	default:
		return nil, false, fmt.Sprintf("unsupported source type %q", kind)
	}
}

func shortRepoReason(err error) string {
	if strings.Contains(err.Error(), "unsupported host") {
		return "unsupported host"
	}
	if strings.Contains(err.Error(), "only https") {
		return "unsupported host"
	}
	return "invalid repository"
}

func parseMarketplaceDoc(data []byte, owner, repo, pluginRoot string) (string, string, []MarketplacePlugin, error) {
	var doc marketplaceDoc
	if err := json.Unmarshal(data, &doc); err != nil {
		return "", "", nil, fmt.Errorf("%w: %v", ErrMarketplaceUnreadable, err)
	}
	if len(doc.Plugins) > marketplaceMaxPlugins {
		return "", "", nil, fmt.Errorf("%w: marketplace has more than %d plugins", ErrMarketplaceUnreadable, marketplaceMaxPlugins)
	}
	out := make([]MarketplacePlugin, 0, len(doc.Plugins))
	seen := map[string]bool{}
	for _, raw := range doc.Plugins {
		var e marketplaceEntryRaw
		if err := json.Unmarshal(raw, &e); err != nil {
			out = append(out, MarketplacePlugin{
				Name:        lenientEntryName(raw),
				Installable: false,
				Reason:      "invalid plugin entry",
			})
			continue
		}
		p := MarketplacePlugin{
			Name:        strings.TrimSpace(e.Name),
			Description: e.Description,
			Version:     e.Version,
			Category:    e.Category,
			Author:      string(e.Author),
			Homepage:    cleanHomepage(e.Homepage),
		}
		if !validPluginName(p.Name) {
			p.Reason = "invalid plugin name"
			out = append(out, p)
			continue
		}
		key := strings.ToLower(p.Name)
		if seen[key] {
			p.Reason = "duplicate plugin name"
			out = append(out, p)
			continue
		}
		seen[key] = true
		spec, ok, reason := resolvePluginSource(e.Source, owner, repo, pluginRoot)
		if !ok {
			p.Reason = reason
		} else {
			p.Installable = true
			p.Spec = spec
		}
		out = append(out, p)
	}
	return doc.Name, doc.Owner.Name, out, nil
}

func allowedRedirectHost(host string) bool {
	switch strings.ToLower(host) {
	case "github.com", "codeload.github.com", "raw.githubusercontent.com":
		return true
	}
	return false
}

func redirectPolicy(base string) func(*http.Request, []*http.Request) error {
	baseURL, _ := url.Parse(base)
	return func(req *http.Request, via []*http.Request) error {
		if len(via) >= marketplaceRedirectMax {
			return errors.New("too many redirects")
		}
		u := req.URL
		if strings.EqualFold(u.Scheme, "https") && allowedRedirectHost(u.Hostname()) && u.User == nil {
			req.Header.Del("Authorization")
			return nil
		}
		if baseURL != nil && len(via) > 0 {
			first := via[0].URL
			if strings.EqualFold(u.Scheme, first.Scheme) && strings.EqualFold(u.Host, first.Host) && u.User == nil {
				req.Header.Del("Authorization")
				return nil
			}
		}
		return fmt.Errorf("redirect to disallowed host %q", u.Host)
	}
}

func getLimited(rawURL, base string, limit int64, timeout time.Duration) ([]byte, int, error) {
	client := &http.Client{Timeout: timeout, CheckRedirect: redirectPolicy(base)}
	req, err := http.NewRequest(http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, 0, err
	}
	req.Header.Del("Authorization")
	resp, err := client.Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<16))
		return nil, resp.StatusCode, nil
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return nil, resp.StatusCode, err
	}
	if int64(len(data)) > limit {
		return nil, resp.StatusCode, errBodyTooLarge
	}
	return data, resp.StatusCode, nil
}

var errBodyTooLarge = errors.New("response exceeds size limit")

func fetchMarketplace(owner, repo string) (string, string, []MarketplacePlugin, error) {
	base := SourceRawBaseURL
	rawURL := base + "/" + url.PathEscape(owner) + "/" + url.PathEscape(repo) + "/HEAD" + marketplaceJSONPath
	data, status, err := getLimited(rawURL, base, marketplaceJSONMaxBytes, marketplaceJSONTimeout)
	if err != nil {
		if errors.Is(err, errBodyTooLarge) {
			return "", "", nil, fmt.Errorf("%w: marketplace.json exceeds %d bytes", ErrMarketplaceUnreadable, marketplaceJSONMaxBytes)
		}
		return "", "", nil, fmt.Errorf("%w: %v", ErrMarketplaceUnreachable, err)
	}
	switch {
	case status == http.StatusNotFound:
		return "", "", nil, ErrMarketplaceNotFound
	case status != http.StatusOK:
		return "", "", nil, fmt.Errorf("%w: unexpected status %d", ErrMarketplaceUnreachable, status)
	}
	var doc marketplaceDoc
	if err := json.Unmarshal(data, &doc); err != nil {
		return "", "", nil, fmt.Errorf("%w: %v", ErrMarketplaceUnreadable, err)
	}
	name, ownerName, plugins, err := parseMarketplaceDoc(data, owner, repo, doc.Metadata.PluginRoot)
	if err != nil {
		return "", "", nil, err
	}
	return name, ownerName, plugins, nil
}

func sourceDir(root string) string {
	return filepath.Join(root, sourcesDirName)
}

func sourceFilePath(root, id string) string {
	return filepath.Join(sourceDir(root), id+".json")
}

func writeJSONFileAtomic(path string, v any) error {
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".tmp-*")
	if err != nil {
		return err
	}
	tmp := f.Name()
	defer os.Remove(tmp)
	if _, err := f.Write(data); err != nil {
		f.Close()
		return err
	}
	if err := f.Chmod(0o600); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func readSourceFile(path string) (MarketplaceSource, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return MarketplaceSource{}, err
	}
	var src MarketplaceSource
	if err := json.Unmarshal(data, &src); err != nil {
		return MarketplaceSource{}, err
	}
	if src.Plugins == nil {
		src.Plugins = []MarketplacePlugin{}
	}
	return src, nil
}

func loadSource(root, id string) (MarketplaceSource, error) {
	if err := validateSourceID(id); err != nil {
		return MarketplaceSource{}, err
	}
	src, err := readSourceFile(sourceFilePath(root, id))
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return MarketplaceSource{}, ErrSourceNotFound
		}
		return MarketplaceSource{}, err
	}
	if src.ID == "" {
		src.ID = id
	}
	if src.Plugins == nil {
		src.Plugins = []MarketplacePlugin{}
	}
	return src, nil
}

func ListMarketplaceSources() ([]MarketplaceSource, error) {
	root, err := MarketRoot()
	if err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(sourceDir(root))
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return []MarketplaceSource{}, nil
		}
		return nil, err
	}
	out := make([]MarketplaceSource, 0, len(entries))
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".json") || e.Name() == installedRecordsFileName {
			continue
		}
		id := strings.TrimSuffix(e.Name(), ".json")
		if validateSourceID(id) != nil {
			continue
		}
		src, err := readSourceFile(filepath.Join(sourceDir(root), e.Name()))
		if err != nil {
			continue
		}
		if src.ID == "" {
			src.ID = id
		}
		if src.Plugins == nil {
			src.Plugins = []MarketplacePlugin{}
		}
		out = append(out, src)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, nil
}

func AddMarketplaceSource(rawRepo string) (MarketplaceSource, error) {
	owner, repo, display, err := ParseGitHubRepo(rawRepo)
	if err != nil {
		return MarketplaceSource{}, err
	}
	id := SourceID(owner, repo)
	root, err := MarketRoot()
	if err != nil {
		return MarketplaceSource{}, err
	}
	sourceMu.Lock()
	defer sourceMu.Unlock()
	if _, err := os.Stat(sourceFilePath(root, id)); err == nil {
		return MarketplaceSource{}, ErrSourceExists
	} else if !errors.Is(err, fs.ErrNotExist) {
		return MarketplaceSource{}, err
	}
	name, ownerName, plugins, err := fetchMarketplace(owner, repo)
	if err != nil {
		return MarketplaceSource{}, err
	}
	src := MarketplaceSource{
		ID:        id,
		Repo:      display,
		Name:      name,
		Owner:     ownerName,
		UpdatedAt: time.Now().UTC(),
		Plugins:   plugins,
	}
	if src.Plugins == nil {
		src.Plugins = []MarketplacePlugin{}
	}
	if err := writeJSONFileAtomic(sourceFilePath(root, id), src); err != nil {
		return MarketplaceSource{}, err
	}
	return src, nil
}

func RefreshMarketplaceSource(id string) (MarketplaceSource, error) {
	id = strings.TrimSpace(id)
	if err := validateSourceID(id); err != nil {
		return MarketplaceSource{}, err
	}
	root, err := MarketRoot()
	if err != nil {
		return MarketplaceSource{}, err
	}
	sourceMu.Lock()
	defer sourceMu.Unlock()
	src, err := loadSource(root, id)
	if err != nil {
		return MarketplaceSource{}, err
	}
	owner, repo, display, err := ParseGitHubRepo(src.Repo)
	if err != nil {
		return MarketplaceSource{}, err
	}
	name, ownerName, plugins, err := fetchMarketplace(owner, repo)
	if err != nil {
		return MarketplaceSource{}, err
	}
	src.Repo = display
	src.Name = name
	src.Owner = ownerName
	src.Plugins = plugins
	if src.Plugins == nil {
		src.Plugins = []MarketplacePlugin{}
	}
	src.UpdatedAt = time.Now().UTC()
	if err := writeJSONFileAtomic(sourceFilePath(root, id), src); err != nil {
		return MarketplaceSource{}, err
	}
	return src, nil
}

func DeleteMarketplaceSource(id string) error {
	id = strings.TrimSpace(id)
	if err := validateSourceID(id); err != nil {
		return err
	}
	root, err := MarketRoot()
	if err != nil {
		return err
	}
	sourceMu.Lock()
	defer sourceMu.Unlock()
	path := sourceFilePath(root, id)
	if _, err := os.Stat(path); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return ErrSourceNotFound
		}
		return err
	}
	return os.Remove(path)
}

func readInstalledRecords(root string) map[string]installedRecord {
	out := map[string]installedRecord{}
	data, err := os.ReadFile(filepath.Join(sourceDir(root), installedRecordsFileName))
	if err != nil {
		return out
	}
	var doc installedDoc
	if json.Unmarshal(data, &doc) != nil {
		return out
	}
	for _, rec := range doc.Plugins {
		if rec.Plugin != "" {
			out[rec.Plugin] = rec
		}
	}
	return out
}

func loadInstalledRecordsSafe() map[string]installedRecord {
	root, err := MarketRoot()
	if err != nil {
		return map[string]installedRecord{}
	}
	return readInstalledRecords(root)
}

func writeInstalledRecords(root string, recs map[string]installedRecord) error {
	doc := installedDoc{Plugins: make([]installedRecord, 0, len(recs))}
	names := make([]string, 0, len(recs))
	for name := range recs {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		doc.Plugins = append(doc.Plugins, recs[name])
	}
	return writeJSONFileAtomic(filepath.Join(sourceDir(root), installedRecordsFileName), doc)
}

// InstalledMarketplacePlugins returns the installed plugin names and the source
// each came from.
func InstalledMarketplacePlugins() map[string]string {
	out := map[string]string{}
	root, err := MarketRoot()
	if err != nil {
		return out
	}
	for name, rec := range readInstalledRecords(root) {
		if info, err := os.Stat(filepath.Join(root, name)); err == nil && info.IsDir() {
			out[name] = rec.Source
		}
	}
	return out
}

func escapeRefPath(ref string) string {
	parts := strings.Split(ref, "/")
	for i, part := range parts {
		parts[i] = url.PathEscape(part)
	}
	return strings.Join(parts, "/")
}

func downloadArchive(rawURL, base, tmpPath string) error {
	client := &http.Client{Timeout: marketplaceArchiveTimeout, CheckRedirect: redirectPolicy(base)}
	req, err := http.NewRequest(http.MethodGet, rawURL, nil)
	if err != nil {
		return fmt.Errorf("%w: %v", ErrArchiveUnreachable, err)
	}
	req.Header.Del("Authorization")
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("%w: %v", ErrArchiveUnreachable, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<16))
		return fmt.Errorf("%w: unexpected status %d", ErrArchiveUnreachable, resp.StatusCode)
	}
	f, err := os.OpenFile(tmpPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	n, copyErr := io.Copy(f, io.LimitReader(resp.Body, marketplaceArchiveMaxBytes+1))
	closeErr := f.Close()
	if copyErr != nil {
		return fmt.Errorf("%w: %v", ErrArchiveUnreachable, copyErr)
	}
	if closeErr != nil {
		return closeErr
	}
	if n > marketplaceArchiveMaxBytes {
		return fmt.Errorf("%w: archive exceeds %d bytes", ErrArchiveInvalid, marketplaceArchiveMaxBytes)
	}
	return nil
}

func sanitizeArchiveName(name string) (string, bool) {
	if name == "" || strings.ContainsRune(name, 0) {
		return "", false
	}
	s := strings.ReplaceAll(name, "\\", "/")
	if strings.HasPrefix(s, "/") {
		return "", false
	}
	for _, part := range strings.Split(s, "/") {
		if part == ".." {
			return "", false
		}
	}
	cleaned := pathpkg.Clean(s)
	if cleaned == "." || cleaned == ".." || strings.HasPrefix(cleaned, "../") || strings.HasPrefix(cleaned, "/") {
		return "", false
	}
	return cleaned, true
}

// portablePath refuses names Windows would read as another path: drive or
// stream separators, reserved devices, and parts ending in a dot or space.
func portablePath(rel string) bool {
	if strings.ContainsRune(rel, ':') || !filepath.IsLocal(filepath.FromSlash(rel)) {
		return false
	}
	for _, part := range strings.Split(rel, "/") {
		if strings.HasSuffix(part, ".") || strings.HasSuffix(part, " ") {
			return false
		}
	}
	return true
}

type archiveMember struct {
	f   *zip.File
	rel string
	dir bool
}

func extractPluginArchive(zr *zip.Reader, sub, dst string) error {
	top := ""
	var members []archiveMember
	seen := map[string]bool{}
	files := 0
	var declared uint64
	for _, f := range zr.File {
		clean, ok := sanitizeArchiveName(f.Name)
		if !ok {
			return fmt.Errorf("%w: unsafe archive member %q", ErrArchiveInvalid, f.Name)
		}
		seg, rel, nested := strings.Cut(clean, "/")
		if top == "" {
			top = seg
		}
		if !nested || seg != top {
			continue
		}
		if sub != "" {
			var inside bool
			if rel, inside = strings.CutPrefix(rel, sub+"/"); !inside {
				continue
			}
		}
		// Only the plugin's own folder is written, so only it has to be plain
		// files whose names mean the same on every system.
		mode := f.FileInfo().Mode()
		isDir := mode.IsDir()
		if !isDir && !mode.IsRegular() {
			return fmt.Errorf("%w: %q is a symlink or special file", ErrArchiveInvalid, rel)
		}
		if !portablePath(rel) {
			return fmt.Errorf("%w: unsafe file name %q", ErrArchiveInvalid, rel)
		}
		key := strings.ToLower(rel)
		if seen[key] {
			return fmt.Errorf("%w: duplicate archive path %q", ErrArchiveInvalid, rel)
		}
		seen[key] = true
		if isDir {
			members = append(members, archiveMember{f: f, rel: rel, dir: true})
			continue
		}
		files++
		if files > marketplaceExtractMaxFiles {
			return fmt.Errorf("%w: archive has more than %d files", ErrArchiveInvalid, marketplaceExtractMaxFiles)
		}
		declared += f.UncompressedSize64
		if declared > uint64(marketplaceExtractMaxBytes) {
			return fmt.Errorf("%w: extracted content exceeds %d bytes", ErrArchiveInvalid, marketplaceExtractMaxBytes)
		}
		members = append(members, archiveMember{f: f, rel: rel})
	}
	if top == "" || len(members) == 0 {
		return fmt.Errorf("%w: plugin folder not found in archive", ErrArchiveInvalid)
	}
	remaining := marketplaceExtractMaxBytes
	for _, m := range members {
		target := filepath.Join(dst, filepath.FromSlash(m.rel))
		if m.dir {
			if err := os.MkdirAll(target, 0o755); err != nil {
				return fmt.Errorf("%w: %v", ErrArchiveInvalid, err)
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return fmt.Errorf("%w: %v", ErrArchiveInvalid, err)
		}
		rc, err := m.f.Open()
		if err != nil {
			return fmt.Errorf("%w: %v", ErrArchiveInvalid, err)
		}
		out, err := os.Create(target)
		if err != nil {
			rc.Close()
			return fmt.Errorf("%w: %v", ErrArchiveInvalid, err)
		}
		n, copyErr := io.Copy(out, io.LimitReader(rc, remaining+1))
		closeErr := out.Close()
		rc.Close()
		if copyErr != nil {
			return fmt.Errorf("%w: %v", ErrArchiveInvalid, copyErr)
		}
		if closeErr != nil {
			return fmt.Errorf("%w: %v", ErrArchiveInvalid, closeErr)
		}
		if n > remaining {
			return fmt.Errorf("%w: extracted content exceeds %d bytes", ErrArchiveInvalid, marketplaceExtractMaxBytes)
		}
		remaining -= n
		if perm := m.f.Mode().Perm(); perm != 0 {
			_ = os.Chmod(target, perm|0o600)
		}
	}
	return nil
}

func downloadAndExtract(spec *PluginSourceSpec, dst string) error {
	if spec == nil {
		return fmt.Errorf("%w: missing source", ErrPluginNotInstallable)
	}
	owner, repo, _, err := ParseGitHubRepo(spec.Repo)
	if err != nil {
		return fmt.Errorf("%w: %v", ErrPluginNotInstallable, err)
	}
	ref := spec.SHA
	if ref == "" {
		ref = spec.Ref
	}
	if ref == "" {
		ref = "HEAD"
	}
	base := SourceCodeloadBaseURL
	rawURL := base + "/" + url.PathEscape(owner) + "/" + url.PathEscape(repo) + "/zip/" + escapeRefPath(ref)
	tmp, err := os.CreateTemp(filepath.Dir(dst), ".archive-*")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	defer os.Remove(tmpPath)
	if err := downloadArchive(rawURL, base, tmpPath); err != nil {
		return err
	}
	zr, err := zip.OpenReader(tmpPath)
	if err != nil {
		return fmt.Errorf("%w: %v", ErrArchiveInvalid, err)
	}
	defer zr.Close()
	return extractPluginArchive(&zr.Reader, spec.Path, dst)
}

func hasPluginContent(dir string) bool {
	checks := []struct {
		rel  string
		kind string
	}{
		{".claude-plugin/plugin.json", "file"},
		{"skills", "dir"},
		{"commands", "dir"},
		{"agents", "dir"},
		{"hooks/hooks.json", "file"},
		{".mcp.json", "file"},
	}
	for _, c := range checks {
		info, err := os.Stat(filepath.Join(dir, filepath.FromSlash(c.rel)))
		if err != nil {
			continue
		}
		if c.kind == "dir" && info.IsDir() {
			return true
		}
		if c.kind == "file" && info.Mode().IsRegular() {
			return true
		}
	}
	return false
}

// writeClaudeManifest gives the plugin the name it was chosen by. A manifest
// with another name would show up, and have to be removed, as something else.
func writeClaudeManifest(dir string, entry *MarketplacePlugin) error {
	path := filepath.Join(dir, ".claude-plugin", "plugin.json")
	manifest := map[string]any{}
	data, err := os.ReadFile(path)
	switch {
	case err == nil:
		if json.Unmarshal(data, &manifest) != nil || manifest == nil {
			return fmt.Errorf("%w: plugin.json is not readable", ErrArchiveInvalid)
		}
		if manifest["name"] == entry.Name {
			return nil
		}
	case errors.Is(err, fs.ErrNotExist):
		manifest["description"] = entry.Description
		manifest["version"] = entry.Version
	default:
		return fmt.Errorf("%w: plugin.json is not readable", ErrArchiveInvalid)
	}
	manifest["name"] = entry.Name
	if data, err = json.MarshalIndent(manifest, "", "  "); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, append(data, '\n'), 0o644)
}

func InstallMarketplacePlugin(sourceID, pluginName, projectRoot string) (ClaudePlugin, error) {
	marketInstallMu.Lock()
	defer marketInstallMu.Unlock()
	sourceID = strings.TrimSpace(sourceID)
	pluginName = strings.TrimSpace(pluginName)
	root, err := MarketRoot()
	if err != nil {
		return ClaudePlugin{}, err
	}
	if err := os.MkdirAll(root, 0o755); err != nil {
		return ClaudePlugin{}, err
	}
	release, err := acquirePluginTrustLock(filepath.Join(root, installedLockName))
	if err != nil {
		return ClaudePlugin{}, err
	}
	defer release()
	src, err := loadSource(root, sourceID)
	if err != nil {
		return ClaudePlugin{}, err
	}
	var entry *MarketplacePlugin
	for i := range src.Plugins {
		if src.Plugins[i].Name == pluginName {
			entry = &src.Plugins[i]
			break
		}
	}
	if entry == nil {
		return ClaudePlugin{}, fmt.Errorf("%w: %s", ErrPluginNotInSource, pluginName)
	}
	if !entry.Installable || entry.Spec == nil {
		reason := entry.Reason
		if reason == "" {
			reason = "not installable"
		}
		return ClaudePlugin{}, fmt.Errorf("%w: %s", ErrPluginNotInstallable, reason)
	}
	if !validPluginName(pluginName) {
		return ClaudePlugin{}, fmt.Errorf("%w: invalid plugin name", ErrPluginNotInstallable)
	}
	target := filepath.Join(root, pluginName)
	for _, p := range DiscoverClaude(projectRoot, UserRoots()...) {
		if p.Name == pluginName && canonicalPath(p.Dir) != canonicalPath(target) {
			return ClaudePlugin{}, fmt.Errorf("%w: %s", ErrPluginNameClash, pluginName)
		}
	}
	recs := readInstalledRecords(root)
	if rec, ok := recs[pluginName]; ok {
		if rec.Source != sourceID || rec.Plugin != pluginName {
			return ClaudePlugin{}, fmt.Errorf("%w: %s", ErrPluginNameClash, pluginName)
		}
	}
	if info, statErr := os.Stat(target); statErr == nil {
		if !info.IsDir() {
			return ClaudePlugin{}, fmt.Errorf("%w: %s", ErrPluginNameClash, pluginName)
		}
		if rec, ok := recs[pluginName]; !ok || rec.Source != sourceID || rec.Plugin != pluginName {
			return ClaudePlugin{}, fmt.Errorf("%w: %s", ErrPluginNameClash, pluginName)
		}
	} else if !errors.Is(statErr, fs.ErrNotExist) {
		return ClaudePlugin{}, statErr
	}
	stage, err := os.MkdirTemp(root, ".install-"+pluginName+"-")
	if err != nil {
		return ClaudePlugin{}, err
	}
	defer os.RemoveAll(stage)
	if err := downloadAndExtract(entry.Spec, stage); err != nil {
		return ClaudePlugin{}, err
	}
	if !hasPluginContent(stage) {
		return ClaudePlugin{}, fmt.Errorf("%w: plugin has no loadable files", ErrArchiveInvalid)
	}
	if err := writeClaudeManifest(stage, entry); err != nil {
		return ClaudePlugin{}, err
	}
	backup := ""
	if _, statErr := os.Stat(target); statErr == nil {
		backup = fmt.Sprintf("%s.old-%d", target, time.Now().UnixNano())
		if err := os.Rename(target, backup); err != nil {
			return ClaudePlugin{}, err
		}
	}
	if err := os.Rename(stage, target); err != nil {
		if backup != "" {
			_ = os.Rename(backup, target)
		}
		return ClaudePlugin{}, err
	}
	if backup != "" {
		_ = os.RemoveAll(backup)
	}
	recs[pluginName] = installedRecord{Plugin: pluginName, Source: sourceID}
	if err := writeInstalledRecords(root, recs); err != nil {
		return ClaudePlugin{}, err
	}
	if err := setEnabled(root, pluginName, true); err != nil {
		return ClaudePlugin{}, err
	}
	pluginDigestCache.clear()
	for _, p := range DiscoverClaude(projectRoot, UserRoots()...) {
		if canonicalPath(p.Dir) == canonicalPath(target) {
			return p, nil
		}
	}
	p := loadClaudePlugin(target)
	p.Source = sourceID
	p.Enabled = true
	return p, nil
}

func writeTrustDocAtomic(path string, doc trustDoc) error {
	data, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	dirPath := filepath.Dir(path)
	if err := os.MkdirAll(dirPath, 0o700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dirPath, ".plugin-trust-*.tmp")
	if err != nil {
		return err
	}
	tmp := f.Name()
	defer os.Remove(tmp)
	if _, err := f.Write(data); err != nil {
		f.Close()
		return err
	}
	if err := f.Chmod(0o600); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func removeTrustEntriesInFile(path, wantDir string) error {
	pluginTrustMu.Lock()
	defer pluginTrustMu.Unlock()
	release, err := acquirePluginTrustLock(path)
	if err != nil {
		return err
	}
	defer release()
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		return err
	}
	var doc trustDoc
	if json.Unmarshal(data, &doc) != nil {
		return nil
	}
	next := make([]trustEntry, 0, len(doc.Trusted))
	changed := false
	for _, e := range doc.Trusted {
		if canonicalPath(e.Dir) == wantDir {
			changed = true
			continue
		}
		next = append(next, e)
	}
	if !changed {
		return nil
	}
	return writeTrustDocAtomic(path, trustDoc{Trusted: next})
}

func removeTrustForDir(projectRoot, dir string) error {
	want := canonicalPath(dir)
	var paths []string
	seen := map[string]bool{}
	add := func(p string) {
		if p == "" {
			return
		}
		key := canonicalPath(p)
		if seen[key] {
			return
		}
		seen[key] = true
		paths = append(paths, p)
	}
	if projectRoot != "" {
		if p, err := trustPath(projectRoot); err == nil {
			add(p)
		}
	}
	if cfg, err := os.UserConfigDir(); err == nil {
		base := filepath.Join(cfg, "createcode", "trust")
		if entries, err := os.ReadDir(base); err == nil {
			for _, e := range entries {
				if e.IsDir() {
					add(filepath.Join(base, e.Name(), "plugin-trust.json"))
				}
			}
		}
	}
	for _, p := range paths {
		if _, err := os.Stat(p); err != nil {
			continue
		}
		if err := removeTrustEntriesInFile(p, want); err != nil {
			return err
		}
	}
	return nil
}

func UninstallMarketplacePlugin(sourceID, pluginName, projectRoot string) error {
	marketInstallMu.Lock()
	defer marketInstallMu.Unlock()
	sourceID = strings.TrimSpace(sourceID)
	pluginName = strings.TrimSpace(pluginName)
	if !validPluginName(pluginName) {
		return fmt.Errorf("%w: %s", ErrPluginNotInstalled, pluginName)
	}
	root, err := MarketRoot()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(root, 0o755); err != nil {
		return err
	}
	release, err := acquirePluginTrustLock(filepath.Join(root, installedLockName))
	if err != nil {
		return err
	}
	defer release()
	recs := readInstalledRecords(root)
	rec, ok := recs[pluginName]
	if !ok {
		return fmt.Errorf("%w: %s", ErrPluginNotInstalled, pluginName)
	}
	if sourceID != "" && rec.Source != "" && rec.Source != sourceID {
		return fmt.Errorf("%w: %s", ErrPluginNotInstalled, pluginName)
	}
	target := filepath.Join(root, pluginName)
	if err := os.RemoveAll(target); err != nil {
		return err
	}
	delete(recs, pluginName)
	if err := writeInstalledRecords(root, recs); err != nil {
		return err
	}
	if err := setEnabled(root, pluginName, false); err != nil {
		return err
	}
	pluginDigestCache.clear()
	return removeTrustForDir(projectRoot, target)
}

func capNames(names []string) []string {
	if len(names) > pluginNamesLimit {
		names = names[:pluginNamesLimit]
	}
	if names == nil {
		return []string{}
	}
	return names
}

func listMarkdownNames(dir string) []string {
	names := []string{}
	if dir == "" {
		return names
	}
	_ = filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			if path != dir && strings.HasPrefix(d.Name(), ".") {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.EqualFold(filepath.Ext(path), ".md") {
			return nil
		}
		rel, err := filepath.Rel(dir, path)
		if err != nil {
			return nil
		}
		rel = strings.TrimSuffix(filepath.ToSlash(rel), filepath.Ext(rel))
		if rel == "" {
			return nil
		}
		names = append(names, strings.ReplaceAll(rel, "/", ":"))
		return nil
	})
	sort.Strings(names)
	return capNames(names)
}

func skillFrontmatterName(content string) string {
	if !strings.HasPrefix(content, "---") {
		return ""
	}
	rest := strings.TrimPrefix(string(content), "---")
	rest = strings.TrimLeft(rest, "\r\n")
	end := strings.Index(rest, "\n---")
	if end < 0 {
		return ""
	}
	for _, line := range strings.Split(rest[:end], "\n") {
		key, value, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		if strings.TrimSpace(key) == "name" {
			return strings.TrimSpace(value)
		}
	}
	return ""
}

func listSkillNames(dir string) []string {
	names := []string{}
	if dir == "" {
		return names
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return names
	}
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		skillFile := filepath.Join(dir, e.Name(), "SKILL.md")
		info, err := os.Stat(skillFile)
		if err != nil || !info.Mode().IsRegular() {
			continue
		}
		name := e.Name()
		if data, err := os.ReadFile(skillFile); err == nil {
			if declared := skillFrontmatterName(string(data)); declared != "" {
				name = declared
			}
		}
		names = append(names, name)
	}
	sort.Strings(names)
	return capNames(names)
}

// listHookCommands is not capped: a person reviews this list before trusting.
func listHookCommands(path string) []string {
	commands := []string{}
	if path == "" {
		return commands
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return commands
	}
	var doc struct {
		Hooks map[string]json.RawMessage `json:"hooks"`
	}
	if json.Unmarshal(data, &doc) != nil {
		return commands
	}
	seen := map[string]bool{}
	for _, raw := range doc.Hooks {
		var groups []struct {
			Hooks []struct {
				Type    string `json:"type"`
				Command string `json:"command"`
			} `json:"hooks"`
		}
		if json.Unmarshal(raw, &groups) != nil {
			continue
		}
		for _, g := range groups {
			for _, h := range g.Hooks {
				if h.Type != "command" {
					continue
				}
				cmd := strings.TrimSpace(h.Command)
				if cmd == "" || seen[cmd] {
					continue
				}
				seen[cmd] = true
				commands = append(commands, cmd)
			}
		}
	}
	sort.Strings(commands)
	return commands
}

func listMCPServers(path string) []string {
	names := []string{}
	if path == "" {
		return names
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return names
	}
	var doc struct {
		MCPServers map[string]json.RawMessage `json:"mcpServers"`
	}
	if json.Unmarshal(data, &doc) != nil {
		return names
	}
	for name := range doc.MCPServers {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

func populatePluginContents(p *ClaudePlugin) {
	p.CommandNames = listMarkdownNames(p.CommandsDir)
	p.SkillNames = listSkillNames(p.SkillsDir)
	p.AgentNames = listMarkdownNames(p.AgentsDir)
	p.HookCommands = listHookCommands(p.HooksPath)
	p.MCPServers = listMCPServers(p.MCPServersPath)
}
