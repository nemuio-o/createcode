package plugin

import (
	"container/list"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"
)

type ClaudePlugin struct {
	Name           string
	Description    string
	Version        string
	Dir            string
	ManifestPath   string
	CommandsDir    string
	SkillsDir      string
	AgentsDir      string
	HooksPath      string
	MCPServersPath string
	Enabled        bool
	// Shared: added by the user to CreateCode, so trust holds in every project.
	Shared       bool
	Trusted      bool
	Warnings     []string
	Commands     int
	Skills       int
	Agents       int
	Source       string
	CommandNames []string
	SkillNames   []string
	AgentNames   []string
	HookCommands []string
	MCPServers   []string
}

func UserRoots() []string {
	if dirs, ok := envDirs("CREATECODE_PLUGIN_ROOTS"); ok {
		return dirs
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return nil
	}
	return []string{filepath.Join(home, ".claude", "plugins")}
}

func envDirs(key string) ([]string, bool) {
	raw, ok := os.LookupEnv(key)
	if !ok {
		return nil, false
	}
	var out []string
	for _, p := range strings.Split(raw, ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out, true
}

func DiscoverClaude(projectRoot string, userRoots ...string) []ClaudePlugin {
	bases := []string{filepath.Join(projectRoot, ".claude", "plugins")}
	bases = append(bases, userRoots...)
	var found []ClaudePlugin
	for _, base := range bases {
		found = append(found, scanPlugins(base)...)
	}
	installs, marketErr := marketInstalls()
	installedSources := loadInstalledRecordsSafe()
	for _, inst := range installs {
		p := loadClaudePlugin(inst.dir)
		if rec, ok := installedSources[inst.id]; ok && rec.Plugin == inst.id {
			p.Source = rec.Source
		}
		found = append(found, p)
	}
	trusted, trustErr := loadTrustStrict(projectRoot)
	sharedTrusted, sharedErr := loadSharedTrust()
	marketByDir := make(map[string]marketInstall, len(installs))
	for _, inst := range installs {
		marketByDir[canonicalPath(inst.dir)] = inst
	}
	byName := map[string]int{}
	out := make([]ClaudePlugin, 0, len(found))
	for _, p := range found {
		if idx, ok := byName[p.Name]; ok {
			out[idx].Warnings = append(out[idx].Warnings, fmt.Sprintf("duplicate plugin name %q at %s ignored", p.Name, p.Dir))
			continue
		}
		p.Enabled = true
		if inst, ok := marketByDir[canonicalPath(p.Dir)]; ok {
			p.Enabled = inst.enabled
			if !inst.enabled {
				p.Warnings = append(p.Warnings, fmt.Sprintf("plugin %q is installed but not enabled; it is not loaded", p.Name))
			}
		}

		p.Shared = inMarketRoot(p.Dir)
		p.Trusted = p.Enabled && (hasTrust(trusted, p) || p.Shared && hasTrust(sharedTrusted, p))
		byName[p.Name] = len(out)
		out = append(out, p)
	}
	if trustErr != nil {
		warning := fmt.Sprintf("plugin trust file unreadable; all plugins are treated as untrusted: %v", trustErr)
		for i := range out {
			out[i].Warnings = append(out[i].Warnings, warning)
		}
	}
	if sharedErr != nil {
		warning := fmt.Sprintf("shared plugin trust file unreadable; trust given for every folder is ignored: %v", sharedErr)
		for i := range out {
			if out[i].Shared {
				out[i].Warnings = append(out[i].Warnings, warning)
			}
		}
	}
	if marketErr != nil {
		warning := fmt.Sprintf("plugin state file unreadable; installed plugins are treated as disabled: %v", marketErr)
		for i := range out {
			out[i].Warnings = append(out[i].Warnings, warning)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

func scanPlugins(dir string) []ClaudePlugin {
	info, err := os.Stat(dir)
	if err != nil || !info.IsDir() {
		return nil
	}
	var out []ClaudePlugin
	_ = filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
		if err != nil || !d.IsDir() || path == dir {
			return nil
		}
		rel, err := filepath.Rel(dir, path)
		if err != nil {
			return nil
		}
		depth := strings.Count(filepath.ToSlash(rel), "/") + 1
		if depth > 3 {
			return filepath.SkipDir
		}
		if isPluginDir(path, depth) {
			out = append(out, loadClaudePlugin(path))
			return filepath.SkipDir
		}
		if depth == 3 {
			return filepath.SkipDir
		}
		return nil
	})
	return out
}

func isPluginDir(dir string, depth int) bool {
	if pathExists(filepath.Join(dir, ".claude-plugin", "plugin.json")) {
		return true
	}
	return depth == 1 && isDirectComponent(dir)
}

func isDirectComponent(dir string) bool {
	for _, name := range []string{"commands", "skills", "agents", "hooks", ".mcp.json"} {
		if pathExists(filepath.Join(dir, name)) {
			return true
		}
	}
	return false
}

func pathExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func isDir(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}

type claudeManifest struct {
	Name         string          `json:"name"`
	Description  string          `json:"description"`
	Version      string          `json:"version"`
	Commands     string          `json:"commands"`
	Skills       string          `json:"skills"`
	Agents       string          `json:"agents"`
	Hooks        string          `json:"hooks"`
	MCPServers   json.RawMessage `json:"mcpServers"`
	LSPServers   json.RawMessage `json:"lspServers"`
	OutputStyles json.RawMessage `json:"outputStyles"`
	Experimental json.RawMessage `json:"experimental"`
	Dependencies json.RawMessage `json:"dependencies"`
}

func loadClaudePlugin(dir string) ClaudePlugin {
	p := ClaudePlugin{
		Name:           filepath.Base(dir),
		Dir:            dir,
		ManifestPath:   filepath.Join(dir, ".claude-plugin", "plugin.json"),
		CommandsDir:    filepath.Join(dir, "commands"),
		SkillsDir:      filepath.Join(dir, "skills"),
		AgentsDir:      filepath.Join(dir, "agents"),
		HooksPath:      filepath.Join(dir, "hooks", "hooks.json"),
		MCPServersPath: filepath.Join(dir, ".mcp.json"),
	}

	if !pathExists(p.ManifestPath) {
		if rootManifest := filepath.Join(dir, "plugin.json"); pathExists(rootManifest) {
			p.ManifestPath = rootManifest
		}
	}
	data, err := os.ReadFile(p.ManifestPath)
	if err != nil {
		p.Warnings = append(p.Warnings, "plugin manifest missing; using directory name")
	} else {
		var m claudeManifest
		if err := json.Unmarshal(data, &m); err != nil {
			p.Warnings = append(p.Warnings, "invalid plugin manifest: "+err.Error())
		} else {
			if m.Name != "" {
				p.Name = m.Name
			}
			p.Description = m.Description
			p.Version = m.Version
			if m.Commands != "" {
				p.CommandsDir = filepath.Join(dir, m.Commands)
			}
			if m.Skills != "" {
				p.SkillsDir = filepath.Join(dir, m.Skills)
			}
			if m.Agents != "" {
				p.AgentsDir = filepath.Join(dir, m.Agents)
			}
			if m.Hooks != "" {
				p.HooksPath = filepath.Join(dir, m.Hooks)
			}
			if len(m.MCPServers) > 0 && string(m.MCPServers) != "null" {
				var path string
				if json.Unmarshal(m.MCPServers, &path) == nil && path != "" {
					p.MCPServersPath = filepath.Join(dir, path)
				} else {
					p.Warnings = append(p.Warnings, "mcpServers object form is not supported; ignored")
				}
			}
			unsupported := []struct {
				key string
				raw json.RawMessage
			}{
				{"lspServers", m.LSPServers},
				{"outputStyles", m.OutputStyles},
				{"experimental", m.Experimental},
				{"dependencies", m.Dependencies},
			}
			for _, u := range unsupported {
				if len(u.raw) > 0 {
					p.Warnings = append(p.Warnings, "unsupported manifest key "+u.key+" ignored")
				}
			}
		}
	}
	p.Commands = countMarkdown(p.CommandsDir)
	p.Skills = countSkillDirs(p.SkillsDir)
	p.Agents = countMarkdown(p.AgentsDir)
	populatePluginContents(&p)
	return p
}

func countMarkdown(dir string) int {
	count := 0
	_ = filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			if path != dir && strings.HasPrefix(d.Name(), ".") {
				return filepath.SkipDir
			}
			return nil
		}
		if strings.EqualFold(filepath.Ext(path), ".md") {
			count++
		}
		return nil
	})
	return count
}

func countSkillDirs(dir string) int {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return 0
	}
	count := 0
	for _, e := range entries {
		if e.IsDir() && pathExists(filepath.Join(dir, e.Name(), "SKILL.md")) {
			count++
		}
	}
	return count
}

type trustEntry struct {
	Dir    string `json:"dir"`
	Name   string `json:"name"`
	Digest string `json:"digest,omitempty"`
}

type digestFile struct {
	rel   string
	path  string
	size  int64
	mtime time.Time
}

const (
	pluginDigestMaxFiles = 5000
	pluginDigestMaxBytes = 256 << 20
)

var errPluginDigestTooLarge = errors.New("plugin is too large to verify (5000 files or 256 MiB limit)")

const pluginDigestCacheMax = 256

type digestCache struct {
	mu    sync.Mutex
	ll    *list.List
	items map[string]*list.Element
}

type digestCacheEntry struct {
	key    string
	digest string
}

func newDigestCache() *digestCache {
	return &digestCache{ll: list.New(), items: map[string]*list.Element{}}
}

func (c *digestCache) get(key string) (string, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if el, ok := c.items[key]; ok {
		c.ll.MoveToFront(el)
		return el.Value.(*digestCacheEntry).digest, true
	}
	return "", false
}

func (c *digestCache) put(key, digest string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if el, ok := c.items[key]; ok {
		el.Value.(*digestCacheEntry).digest = digest
		c.ll.MoveToFront(el)
		return
	}
	c.items[key] = c.ll.PushFront(&digestCacheEntry{key: key, digest: digest})
	for c.ll.Len() > pluginDigestCacheMax {
		oldest := c.ll.Back()
		if oldest == nil {
			break
		}
		c.ll.Remove(oldest)
		delete(c.items, oldest.Value.(*digestCacheEntry).key)
	}
}

func (c *digestCache) clear() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.ll.Init()
	c.items = map[string]*list.Element{}
}

func (c *digestCache) len() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.ll.Len()
}

var pluginDigestCache = newDigestCache()

func pluginFiles(p ClaudePlugin) ([]digestFile, error) {
	g := digestCollector{
		seenDirs:  map[string]bool{},
		seenFiles: map[string]bool{},
	}
	if err := g.addTree(p.Dir, canonicalPath(p.Dir), ""); err != nil {
		return nil, err
	}
	for _, extra := range []string{
		p.ManifestPath, p.CommandsDir, p.SkillsDir, p.AgentsDir, p.HooksPath, p.MCPServersPath,
	} {
		if err := g.addExtra(extra); err != nil {
			return nil, err
		}
	}
	sort.Slice(g.files, func(i, j int) bool { return g.files[i].rel < g.files[j].rel })
	return g.files, nil
}

type digestCollector struct {
	seenDirs  map[string]bool
	seenFiles map[string]bool
	files     []digestFile
	total     int64
}

func (g *digestCollector) addExtra(path string) error {
	if path == "" {
		return nil
	}
	info, err := os.Stat(path)
	if err != nil || (!info.IsDir() && !info.Mode().IsRegular()) {
		return nil
	}
	canon := canonicalPath(path)
	label := "manifest:" + filepath.ToSlash(canon)
	if info.IsDir() {
		if g.seenDirs[canon] {
			return nil
		}
		return g.addTree(path, canon, label+"/")
	}
	return g.addFile(path, canon, label, info)
}

// addTree walks root, whose canonical path is canon. Resolving links is slow on
// Windows, so only entries that are links are resolved again.
func (g *digestCollector) addTree(root, canon, prefix string) error {
	info, err := os.Stat(root)
	if err != nil {
		return nil
	}
	if !info.IsDir() {
		return g.addFile(root, canon, strings.TrimSuffix(prefix, "/"), info)
	}
	if g.seenDirs[canon] {
		return nil
	}
	g.seenDirs[canon] = true
	entries, err := os.ReadDir(root)
	if err != nil {
		return err
	}
	for _, e := range entries {
		name := e.Name()
		full := filepath.Join(root, name)
		var st os.FileInfo
		var statErr error
		var child string
		if e.Type()&^os.ModeDir == 0 {
			st, statErr = e.Info()
			child = filepath.Join(canon, name)
			if runtime.GOOS == "windows" {
				child = strings.ToLower(child)
			}
		} else {
			st, statErr = os.Stat(full)
			child = canonicalPath(full)
		}
		if statErr != nil {
			continue
		}
		if st.IsDir() {
			switch name {
			case ".git", "node_modules":
				continue
			}
			if err := g.addTree(full, child, prefix+name+"/"); err != nil {
				return err
			}
			continue
		}
		if err := g.addFile(full, child, prefix+name, st); err != nil {
			return err
		}
	}
	return nil
}

func (g *digestCollector) addFile(path, canon, rel string, info os.FileInfo) error {
	if !info.Mode().IsRegular() || g.seenFiles[canon] {
		return nil
	}
	g.seenFiles[canon] = true
	g.files = append(g.files, digestFile{
		rel:   filepath.ToSlash(rel),
		path:  path,
		size:  info.Size(),
		mtime: info.ModTime(),
	})
	g.total += info.Size()
	if len(g.files) > pluginDigestMaxFiles || g.total > pluginDigestMaxBytes {
		return errPluginDigestTooLarge
	}
	return nil
}

func pluginDigest(p ClaudePlugin) string {
	digest, _ := pluginDigestChecked(p)
	return digest
}

func PluginDigest(p ClaudePlugin) string {
	return pluginDigest(p)
}

func pluginDigestChecked(p ClaudePlugin) (string, error) {
	return pluginDigestWithCache(p, true)
}

func pluginDigestUncached(p ClaudePlugin) (string, error) {
	return pluginDigestWithCache(p, false)
}

func pluginDigestWithCache(p ClaudePlugin, useCache bool) (string, error) {
	files, err := pluginFiles(p)
	if err != nil {
		return "", err
	}
	var key strings.Builder
	key.WriteString(canonicalPath(p.Dir))
	for _, f := range files {
		fmt.Fprintf(&key, "|%s\x00%d\x00%d", f.rel, f.mtime.UnixNano(), f.size)
	}
	k := key.String()
	if useCache {
		if cached, ok := pluginDigestCache.get(k); ok {
			return cached, nil
		}
	}

	h := sha256.New()
	for _, f := range files {
		data, err := os.ReadFile(f.path)
		if err != nil {
			return "", err
		}
		fmt.Fprintf(h, "%s\x00%d\x00", f.rel, len(data))
		h.Write(data)
	}
	digest := hex.EncodeToString(h.Sum(nil))
	if useCache {
		pluginDigestCache.put(k, digest)
	}
	return digest, nil
}

type trustDoc struct {
	Trusted []trustEntry `json:"trusted"`
}

func canonicalPath(p string) string {
	abs, err := filepath.Abs(p)
	if err == nil {
		p = abs
	}
	if resolved, err := filepath.EvalSymlinks(p); err == nil {
		p = resolved
	}
	p = filepath.Clean(p)
	if runtime.GOOS == "windows" {
		p = strings.ToLower(p)
	}
	return p
}

func trustPath(projectRoot string) (string, error) {
	cfg, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256([]byte(canonicalPath(projectRoot)))
	return filepath.Join(cfg, "createcode", "trust", hex.EncodeToString(sum[:])[:16], "plugin-trust.json"), nil
}

// sharedTrustPath holds trust for plugins in the user's own plugin folder.
// "user" cannot collide with a project, whose folder name is 16 hex digits.
func sharedTrustPath() (string, error) {
	cfg, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(cfg, "createcode", "trust", "user", "plugin-trust.json"), nil
}

// inMarketRoot reports whether dir is a plugin the user added to CreateCode.
// Links are resolved, so a link to a folder elsewhere stays trusted per project.
func inMarketRoot(dir string) bool {
	root, err := marketRoot()
	return err == nil && filepath.Dir(canonicalPath(dir)) == canonicalPath(root)
}

func loadSharedTrust() ([]trustEntry, error) {
	path, err := sharedTrustPath()
	if err != nil {
		return nil, err
	}
	return loadTrustFile(path)
}

func loadTrustStrict(projectRoot string) ([]trustEntry, error) {
	path, err := trustPath(projectRoot)
	if err != nil {
		return nil, err
	}
	return loadTrustFile(path)
}

func loadTrustFile(path string) ([]trustEntry, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	var doc trustDoc
	if err := json.Unmarshal(data, &doc); err != nil {
		return nil, fmt.Errorf("plugin trust file is corrupt: %w", err)
	}
	return doc.Trusted, nil
}

func hasTrust(entries []trustEntry, p ClaudePlugin) bool {
	want := canonicalPath(p.Dir)
	digest := pluginDigest(p)
	if digest == "" {
		return false
	}
	for _, e := range entries {
		if e.Name == p.Name && e.Digest != "" && e.Digest == digest && canonicalPath(e.Dir) == want {
			return true
		}
	}
	return false
}

var pluginTrustMu sync.Mutex

const (
	pluginTrustLockTimeout = 3 * time.Second

	pluginTrustLockStale = 30 * time.Second
)

var beforeTrustWriteHook func()

func pluginTrustLockToken() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(b[:]), nil
}

func acquirePluginTrustLock(path string) (func(), error) {
	lock := path + ".lock"
	if err := os.MkdirAll(filepath.Dir(lock), 0o700); err != nil {
		return nil, err
	}
	deadline := time.Now().Add(pluginTrustLockTimeout)
	for {
		token, err := pluginTrustLockToken()
		if err != nil {
			return nil, err
		}
		f, err := os.OpenFile(lock, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if err == nil {
			if _, err := f.WriteString(token); err != nil {
				f.Close()
				_ = os.Remove(lock)
				return nil, err
			}
			if err := f.Close(); err != nil {
				_ = os.Remove(lock)
				return nil, err
			}
			var once sync.Once
			return func() {
				once.Do(func() {

					if data, err := os.ReadFile(lock); err == nil && strings.TrimSpace(string(data)) == token {
						_ = os.Remove(lock)
					}
				})
			}, nil
		}
		if !os.IsExist(err) {
			return nil, err
		}

		if info, statErr := os.Stat(lock); statErr == nil && time.Since(info.ModTime()) > pluginTrustLockStale {
			_ = os.Remove(lock)
			continue
		}
		if time.Now().After(deadline) {
			return nil, errors.New("plugin trust file is busy; retry")
		}
		time.Sleep(20 * time.Millisecond)
	}
}

var ErrPluginChanged = errors.New("plugin changed; review it again")

func SetTrusted(projectRoot, name string, trusted bool) error {
	return SetTrustedExpected(projectRoot, name, trusted, "")
}

// SetTrustedExpected allows a plugin to load, or stops it. For a plugin the
// user added to CreateCode this holds in every project; for one found in a
// folder, only in projectRoot.
func SetTrustedExpected(projectRoot, name string, trusted bool, expectedDigest string) error {
	if strings.TrimSpace(name) == "" {
		return errors.New("plugin name is required")
	}
	var found *ClaudePlugin
	for _, p := range DiscoverClaude(projectRoot, UserRoots()...) {
		if p.Name == name {
			p := p
			found = &p
			break
		}
	}
	if found == nil {
		return fmt.Errorf("unknown plugin %q", name)
	}
	dir := found.Dir
	if found.Shared && !trusted {
		// Trust given per project by earlier versions must end as well.
		return removeTrustForDir(projectRoot, dir)
	}
	pluginTrustMu.Lock()
	defer pluginTrustMu.Unlock()
	path, err := trustPath(projectRoot)
	if found.Shared {
		path, err = sharedTrustPath()
	}
	if err != nil {
		return err
	}
	release, err := acquirePluginTrustLock(path)
	if err != nil {
		return err
	}
	defer release()

	digest := ""
	if trusted {
		digest, err = pluginDigestChecked(*found)
		if err != nil {
			return fmt.Errorf("cannot verify plugin %q: %w", name, err)
		}
		if digest == "" {
			return fmt.Errorf("cannot read plugin %q content", name)
		}
		if expectedDigest != "" && digest != expectedDigest {
			return ErrPluginChanged
		}
	}
	want := canonicalPath(dir)
	current, err := loadTrustFile(path)
	if err != nil {
		return err
	}
	next := make([]trustEntry, 0, len(current)+1)
	for _, e := range current {
		if e.Name == name && canonicalPath(e.Dir) == want {
			continue
		}
		next = append(next, e)
	}
	if trusted {
		next = append(next, trustEntry{Dir: dir, Name: name, Digest: digest})
	}
	sort.Slice(next, func(i, j int) bool {
		if next[i].Dir != next[j].Dir {
			return next[i].Dir < next[j].Dir
		}
		return next[i].Name < next[j].Name
	})
	if trusted {
		if beforeTrustWriteHook != nil {
			beforeTrustWriteHook()
		}

		recheck, err := pluginDigestUncached(*found)
		if err != nil {
			return fmt.Errorf("cannot verify plugin %q: %w", name, err)
		}
		if recheck != digest {
			return fmt.Errorf("%w: plugin changed while granting trust; review it again", ErrPluginChanged)
		}
		if expectedDigest != "" && recheck != expectedDigest {
			return ErrPluginChanged
		}
	}
	data, err := json.MarshalIndent(trustDoc{Trusted: next}, "", "  ")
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

func PluginCommands(projectRoot string) []ClaudePlugin {
	var out []ClaudePlugin
	for _, p := range DiscoverClaude(projectRoot, UserRoots()...) {
		if p.Trusted && isDir(p.CommandsDir) {
			out = append(out, p)
		}
	}
	return out
}
