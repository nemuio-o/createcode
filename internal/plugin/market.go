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
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	catalogDirName  = "catalog"
	stateFileName   = "state.json"
	catalogURLEnv   = "CREATECODE_PLUGIN_CATALOG"
	pluginHomeEnv   = "CREATECODE_PLUGIN_HOME"
	catalogTimeout  = 10 * time.Second
	maxCatalogBytes = 1 << 20
	maxPluginBytes  = 50 << 20
)

var (
	pluginIDPattern    = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]*$`)
	marketHTTPClient   = &http.Client{Timeout: catalogTimeout}
	errPluginTooLarge  = errors.New("plugin exceeds the 50 MiB size limit")
	errCatalogTooLarge = errors.New("plugin catalog exceeds the 1 MiB size limit")
	marketStateMu      sync.Mutex
	marketInstallMu    sync.Mutex
)

// Manifest is the plugin.json contract used by catalog entries and installed
// plugins.
type Manifest struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Version     string `json:"version"`
	Entry       string `json:"entry"`
	Description string `json:"description,omitempty"`
}

// CatalogEntry is a manifest plus where to copy it from.
type CatalogEntry struct {
	Manifest
	Source string `json:"source"`
}

// Installed describes one plugin under the plugins home.
type Installed struct {
	ID          string
	Name        string
	Version     string
	Entry       string
	Description string
	Dir         string
	Enabled     bool
}

// MarketRoot returns ~/.createcode/plugins. CREATECODE_PLUGIN_HOME overrides it
// for tests and custom installs.
func MarketRoot() (string, error) {
	if v := strings.TrimSpace(os.Getenv(pluginHomeEnv)); v != "" {
		return filepath.Abs(v)
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".createcode", "plugins"), nil
}

// Catalog merges the local catalog directory with the optional remote catalog.
// Local entries win when ids collide.
func Catalog() ([]CatalogEntry, error) {
	root, err := MarketRoot()
	if err != nil {
		return nil, err
	}
	local, err := readLocalCatalog(filepath.Join(root, catalogDirName))
	if err != nil {
		return nil, err
	}
	raw := strings.TrimSpace(os.Getenv(catalogURLEnv))
	if raw == "" {
		return local, nil
	}
	remote, err := fetchCatalog(raw)
	if err != nil {
		return nil, err
	}
	seen := make(map[string]bool, len(local))
	for _, e := range local {
		seen[e.ID] = true
	}
	merged := local
	for _, e := range remote {
		if !seen[e.ID] {
			merged = append(merged, e)
			seen[e.ID] = true
		}
	}
	sort.Slice(merged, func(i, j int) bool { return merged[i].ID < merged[j].ID })
	return merged, nil
}

// CatalogConfigured reports whether the current server can offer any catalog
// source. A configured remote URL counts even when its catalog is empty; local
// sources count only when they contain at least one valid entry.
func CatalogConfigured(entries []CatalogEntry) bool {
	return strings.TrimSpace(os.Getenv(catalogURLEnv)) != "" || len(entries) > 0
}

func readLocalCatalog(dir string) ([]CatalogEntry, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	var out []CatalogEntry
	for _, e := range entries {
		if !e.IsDir() || strings.HasPrefix(e.Name(), ".") {
			continue
		}
		pluginDir := filepath.Join(dir, e.Name())
		m, err := readManifest(pluginDir)
		if err != nil || ValidateManifest(m) != nil {
			continue
		}
		out = append(out, CatalogEntry{Manifest: m, Source: pluginDir})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, nil
}

type catalogDoc struct {
	Plugins []CatalogEntry `json:"plugins"`
}

func fetchCatalog(rawURL string) ([]CatalogEntry, error) {
	data, err := fetchURL(rawURL, maxCatalogBytes)
	if err != nil {
		return nil, fmt.Errorf("read plugin catalog %s: %w", rawURL, err)
	}
	var entries []CatalogEntry
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) > 0 && trimmed[0] == '[' {
		if err := json.Unmarshal(trimmed, &entries); err != nil {
			return nil, fmt.Errorf("parse plugin catalog %s: %w", rawURL, err)
		}
	} else {
		var doc catalogDoc
		if err := json.Unmarshal(trimmed, &doc); err != nil {
			return nil, fmt.Errorf("parse plugin catalog %s: %w", rawURL, err)
		}
		entries = doc.Plugins
	}
	out := make([]CatalogEntry, 0, len(entries))
	for _, e := range entries {
		if err := ValidateManifest(e.Manifest); err != nil {
			return nil, fmt.Errorf("plugin catalog %s: %w", rawURL, err)
		}
		if strings.TrimSpace(e.Source) == "" {
			return nil, fmt.Errorf("plugin catalog %s: plugin %q has no source", rawURL, e.ID)
		}
		if !isURL(e.Source) {
			if hasParentRef(e.Source) {
				return nil, fmt.Errorf("plugin catalog %s: plugin %q source escapes its directory", rawURL, e.ID)
			}
			e.Source = resolveRemoteSource(rawURL, e.Source)
		}
		out = append(out, e)
	}
	return out, nil
}

func resolveRemoteSource(base, src string) string {
	u, err := url.Parse(base)
	if err != nil {
		return src
	}
	ref, err := url.Parse(src)
	if err != nil {
		return src
	}
	return u.ResolveReference(ref).String()
}

func fetchURL(raw string, limit int64) ([]byte, error) {
	if !isURL(raw) {
		return nil, fmt.Errorf("unsupported plugin source %q", raw)
	}
	req, err := http.NewRequest(http.MethodGet, raw, nil)
	if err != nil {
		return nil, err
	}
	resp, err := marketHTTPClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("unexpected status %s", resp.Status)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		if limit == maxCatalogBytes {
			return nil, errCatalogTooLarge
		}
		return nil, errPluginTooLarge
	}
	return data, nil
}

func isURL(s string) bool {
	l := strings.ToLower(strings.TrimSpace(s))
	return strings.HasPrefix(l, "http://") || strings.HasPrefix(l, "https://")
}

// ValidateManifest rejects manifests that would break path containment or the
// catalog id rules.
func ValidateManifest(m Manifest) error {
	if !pluginIDPattern.MatchString(m.ID) {
		return fmt.Errorf("invalid plugin id %q", m.ID)
	}
	if strings.TrimSpace(m.Name) == "" {
		return fmt.Errorf("plugin %q: name is required", m.ID)
	}
	if strings.TrimSpace(m.Version) == "" {
		return fmt.Errorf("plugin %q: version is required", m.ID)
	}
	if err := validateRelPath(m.Entry); err != nil {
		return fmt.Errorf("plugin %q: entry: %w", m.ID, err)
	}
	return nil
}

func validateRelPath(p string) error {
	if strings.TrimSpace(p) == "" {
		return errors.New("path is required")
	}
	if strings.ContainsRune(p, 0) {
		return errors.New("path contains a NUL byte")
	}
	if filepath.VolumeName(p) != "" || strings.ContainsRune(p, ':') {
		return fmt.Errorf("path %q must be relative", p)
	}
	if strings.HasPrefix(p, "/") || strings.HasPrefix(p, "\\") {
		return fmt.Errorf("path %q must be relative", p)
	}
	if hasParentRef(p) {
		return fmt.Errorf("path %q escapes its directory", p)
	}
	if filepath.Clean(filepath.FromSlash(strings.ReplaceAll(p, "\\", "/"))) == "." {
		return fmt.Errorf("path %q is not a file", p)
	}
	return nil
}

func hasParentRef(p string) bool {
	for _, part := range strings.Split(filepath.ToSlash(p), "/") {
		if part == ".." {
			return true
		}
	}
	return false
}

func resolveInside(root, rel string) (string, error) {
	if err := validateRelPath(rel); err != nil {
		return "", err
	}
	p := filepath.Join(root, filepath.FromSlash(strings.ReplaceAll(rel, "\\", "/")))
	back, err := filepath.Rel(root, p)
	if err != nil || back == ".." || filepath.IsAbs(back) || strings.HasPrefix(back, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("path %q escapes the plugin directory", rel)
	}
	return p, nil
}

func readManifest(dir string) (Manifest, error) {
	for _, rel := range []string{"plugin.json", filepath.Join(".claude-plugin", "plugin.json")} {
		path := filepath.Join(dir, rel)
		info, err := os.Stat(path)
		if err != nil || !info.Mode().IsRegular() {
			continue
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return Manifest{}, err
		}
		var m Manifest
		if err := json.Unmarshal(data, &m); err != nil {
			return Manifest{}, fmt.Errorf("invalid plugin manifest %s: %w", path, err)
		}
		return m, nil
	}
	return Manifest{}, fmt.Errorf("plugin manifest plugin.json not found in %s", dir)
}

// Install copies or downloads the catalog plugin named id into the plugins
// home. It refuses to overwrite an existing install unless force is set.
func Install(id string, force bool) error {
	marketInstallMu.Lock()
	defer marketInstallMu.Unlock()
	id = strings.TrimSpace(id)
	if !pluginIDPattern.MatchString(id) {
		return fmt.Errorf("invalid plugin id %q", id)
	}
	entries, err := Catalog()
	if err != nil {
		return err
	}
	var found *CatalogEntry
	for i := range entries {
		if entries[i].ID == id {
			found = &entries[i]
			break
		}
	}
	if found == nil {
		return fmt.Errorf("plugin %q was not found in the catalog", id)
	}
	if strings.TrimSpace(found.Source) == "" {
		return fmt.Errorf("plugin %q has no source", id)
	}
	root, err := MarketRoot()
	if err != nil {
		return err
	}
	target := filepath.Join(root, id)
	if _, err := os.Stat(target); err == nil {
		if !force {
			return fmt.Errorf("plugin %q is already installed (use --force to replace it)", id)
		}
	} else if !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if err := os.MkdirAll(root, 0o755); err != nil {
		return err
	}
	tmp, err := os.MkdirTemp(root, ".install-"+id+"-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	if err := fetchPlugin(found.Source, tmp); err != nil {
		return fmt.Errorf("install plugin %q: %w", id, err)
	}
	if _, err := verifyInstalled(tmp, id); err != nil {
		return fmt.Errorf("install plugin %q: %w", id, err)
	}
	backup := ""
	if _, err := os.Stat(target); err == nil {
		backup = fmt.Sprintf("%s.old-%d", target, time.Now().UnixNano())
		if err := os.Rename(target, backup); err != nil {
			return err
		}
	}
	if err := os.Rename(tmp, target); err != nil {
		if backup != "" {
			_ = os.Rename(backup, target)
		}
		return err
	}
	if backup != "" {
		_ = os.RemoveAll(backup)
	}
	return nil
}

func fetchPlugin(source, dst string) error {
	if isURL(source) {
		data, err := fetchURL(source, maxPluginBytes)
		if err != nil {
			return err
		}
		if len(data) >= 4 && bytes.Equal(data[:4], []byte("PK\x03\x04")) {
			return extractZip(data, dst)
		}
		return os.WriteFile(filepath.Join(dst, "plugin.json"), data, 0o644)
	}
	info, err := os.Stat(source)
	if err != nil {
		return err
	}
	if info.IsDir() {
		return copyTree(source, dst)
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("unsupported plugin source %q", source)
	}
	if info.Size() > maxPluginBytes {
		return errPluginTooLarge
	}
	data, err := os.ReadFile(source)
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dst, "plugin.json"), data, 0o644)
}

func copyTree(src, dst string) error {
	total := int64(0)
	return filepath.WalkDir(src, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if path == src {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		out := filepath.Join(dst, rel)
		if info.IsDir() {
			return os.MkdirAll(out, 0o755)
		}
		if !info.Mode().IsRegular() {
			return nil
		}
		total += info.Size()
		if total > maxPluginBytes {
			return errPluginTooLarge
		}
		return copyFile(path, out, maxPluginBytes)
	})
}

func copyFile(src, dst string, limit int64) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	n, err := io.Copy(out, io.LimitReader(in, limit+1))
	if closeErr := out.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	if n > limit {
		return errPluginTooLarge
	}
	return nil
}

func extractZip(data []byte, dst string) error {
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return fmt.Errorf("invalid plugin archive: %w", err)
	}
	total := uint64(0)
	for _, f := range zr.File {
		target, err := resolveInside(dst, f.Name)
		if err != nil {
			return fmt.Errorf("archive member %q: %w", f.Name, err)
		}
		if f.FileInfo().Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("archive member %q is a symlink", f.Name)
		}
		if f.FileInfo().IsDir() {
			if err := os.MkdirAll(target, 0o755); err != nil {
				return err
			}
			continue
		}
		total += f.UncompressedSize64
		if total > maxPluginBytes {
			return errPluginTooLarge
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		rc, err := f.Open()
		if err != nil {
			return err
		}
		out, err := os.Create(target)
		if err != nil {
			rc.Close()
			return err
		}
		n, copyErr := io.Copy(out, io.LimitReader(rc, maxPluginBytes+1))
		closeErr := out.Close()
		rc.Close()
		if copyErr != nil {
			return copyErr
		}
		if closeErr != nil {
			return closeErr
		}
		if n > maxPluginBytes {
			return errPluginTooLarge
		}
	}
	return nil
}

func verifyInstalled(dir, wantID string) (Manifest, error) {
	m, err := readManifest(dir)
	if err != nil {
		return Manifest{}, err
	}
	if err := ValidateManifest(m); err != nil {
		return Manifest{}, err
	}
	if m.ID != wantID {
		return Manifest{}, fmt.Errorf("manifest id %q does not match installed id %q", m.ID, wantID)
	}
	entryPath, err := resolveInside(dir, m.Entry)
	if err != nil {
		return Manifest{}, err
	}
	info, err := os.Stat(entryPath)
	if err != nil {
		return Manifest{}, fmt.Errorf("entry %q: %w", m.Entry, err)
	}
	if !info.Mode().IsRegular() {
		return Manifest{}, fmt.Errorf("entry %q is not a file", m.Entry)
	}
	return m, nil
}

// Enable marks an installed plugin as enabled.
func Enable(id string) error {
	marketInstallMu.Lock()
	defer marketInstallMu.Unlock()
	id = strings.TrimSpace(id)
	if !pluginIDPattern.MatchString(id) {
		return fmt.Errorf("invalid plugin id %q", id)
	}
	root, err := MarketRoot()
	if err != nil {
		return err
	}
	if _, err := verifyInstalled(filepath.Join(root, id), id); err != nil {
		return fmt.Errorf("cannot enable plugin %q: %w", id, err)
	}
	return setEnabled(root, id, true)
}

// Disable clears the enabled flag for id.
func Disable(id string) error {
	marketInstallMu.Lock()
	defer marketInstallMu.Unlock()
	id = strings.TrimSpace(id)
	if !pluginIDPattern.MatchString(id) {
		return fmt.Errorf("invalid plugin id %q", id)
	}
	root, err := MarketRoot()
	if err != nil {
		return err
	}
	return setEnabled(root, id, false)
}

func setEnabled(root, id string, enabled bool) error {
	marketStateMu.Lock()
	defer marketStateMu.Unlock()
	state, err := readState(root)
	if err != nil {
		return err
	}
	next := make([]string, 0, len(state.Enabled)+1)
	seen := false
	for _, e := range state.Enabled {
		if e == id {
			if !enabled {
				continue
			}
			seen = true
		}
		next = append(next, e)
	}
	if enabled && !seen {
		next = append(next, id)
	}
	state.Enabled = next
	return writeState(root, state)
}

// Remove deletes an installed plugin and clears its enabled flag.
func Remove(id string) error {
	marketInstallMu.Lock()
	defer marketInstallMu.Unlock()
	id = strings.TrimSpace(id)
	if !pluginIDPattern.MatchString(id) {
		return fmt.Errorf("invalid plugin id %q", id)
	}
	root, err := MarketRoot()
	if err != nil {
		return err
	}
	target := filepath.Join(root, id)
	info, err := os.Stat(target)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("plugin %q is not installed", id)
		}
		return err
	}
	if !info.IsDir() {
		return fmt.Errorf("plugin %q is not installed", id)
	}
	if err := os.RemoveAll(target); err != nil {
		return err
	}
	marketStateMu.Lock()
	defer marketStateMu.Unlock()
	state, err := readState(root)
	if err != nil {
		return err
	}
	next := state.Enabled[:0]
	for _, e := range state.Enabled {
		if e != id {
			next = append(next, e)
		}
	}
	state.Enabled = next
	return writeState(root, state)
}

// List returns installed plugins sorted by id.
func List() ([]Installed, error) {
	root, err := MarketRoot()
	if err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	state, err := readState(root)
	if err != nil {
		return nil, err
	}
	enabled := make(map[string]bool, len(state.Enabled))
	for _, id := range state.Enabled {
		enabled[id] = true
	}
	var out []Installed
	for _, e := range entries {
		name := e.Name()
		if !e.IsDir() || name == catalogDirName || strings.HasPrefix(name, ".") {
			continue
		}
		dir := filepath.Join(root, name)
		m, err := verifyInstalled(dir, name)
		if err != nil {
			continue
		}
		out = append(out, Installed{
			ID:          m.ID,
			Name:        m.Name,
			Version:     m.Version,
			Entry:       m.Entry,
			Description: m.Description,
			Dir:         dir,
			Enabled:     enabled[m.ID],
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, nil
}

type stateDoc struct {
	Enabled []string `json:"enabled"`
}

func readState(root string) (stateDoc, error) {
	data, err := os.ReadFile(filepath.Join(root, stateFileName))
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return stateDoc{}, nil
		}
		return stateDoc{}, err
	}
	var state stateDoc
	if err := json.Unmarshal(data, &state); err != nil {
		return stateDoc{}, fmt.Errorf("plugin state file is corrupt: %w", err)
	}
	return state, nil
}

func writeState(root string, state stateDoc) error {
	sort.Strings(state.Enabled)
	unique := state.Enabled[:0]
	for _, id := range state.Enabled {
		if len(unique) == 0 || unique[len(unique)-1] != id {
			unique = append(unique, id)
		}
	}
	state.Enabled = unique
	data, err := json.MarshalIndent(state, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	if err := os.MkdirAll(root, 0o755); err != nil {
		return err
	}
	f, err := os.CreateTemp(root, ".state-*.tmp")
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
	return os.Rename(tmp, filepath.Join(root, stateFileName))
}
