package plugin

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
)

func isolateSourceEnv(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("APPDATA", filepath.Join(home, "appdata"))
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, "config"))
	pluginHome := t.TempDir()
	t.Setenv("CREATECODE_PLUGIN_HOME", pluginHome)
	return pluginHome
}

func pointBasesAt(t *testing.T, base string) {
	t.Helper()
	oldRaw := SourceRawBaseURL
	oldCodeload := SourceCodeloadBaseURL
	oldAPI := SourceAPIBaseURL
	SourceRawBaseURL = base
	SourceCodeloadBaseURL = base
	SourceAPIBaseURL = base
	t.Cleanup(func() {
		SourceRawBaseURL = oldRaw
		SourceCodeloadBaseURL = oldCodeload
		SourceAPIBaseURL = oldAPI
	})
}

type testZipEntry struct {
	Name    string
	Content string
	Mode    os.FileMode
}

func buildTestZip(t *testing.T, entries []testZipEntry) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, e := range entries {
		mode := e.Mode
		if mode == 0 {
			mode = 0o644
		}
		hdr := &zip.FileHeader{Name: e.Name, Method: zip.Deflate}
		hdr.SetMode(mode)
		w, err := zw.CreateHeader(hdr)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(e.Content)); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func marketplaceJSON(t *testing.T, doc map[string]any) []byte {
	t.Helper()
	data, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestParseGitHubRepoValidation(t *testing.T) {
	valid := []struct {
		in      string
		display string
		id      string
	}{
		{"owner/repo", "owner/repo", "owner~repo"},
		{"https://github.com/owner/repo", "owner/repo", "owner~repo"},
		{"https://github.com/owner/repo.git", "owner/repo", "owner~repo"},
		{"https://github.com/owner/repo/", "owner/repo", "owner~repo"},
		{"https://github.com/owner/repo.git/", "owner/repo", "owner~repo"},
		{"Own-er/re_po.x", "Own-er/re_po.x", "own-er~re_po.x"},
	}
	for _, tc := range valid {
		owner, repo, display, err := ParseGitHubRepo(tc.in)
		if err != nil {
			t.Fatalf("ParseGitHubRepo(%q): %v", tc.in, err)
		}
		if display != tc.display || SourceID(owner, repo) != tc.id {
			t.Fatalf("ParseGitHubRepo(%q) = %s/%s (%s), want %s (%s)", tc.in, owner, repo, SourceID(owner, repo), tc.display, tc.id)
		}
	}
	invalid := []string{
		"",
		"owner",
		"owner/",
		"/repo",
		"owner/repo/extra",
		"https://gitlab.com/owner/repo",
		"http://github.com/owner/repo",
		"git@github.com:owner/repo.git",
		"https://github.com.evil.com/owner/repo",
		"https://user@github.com/owner/repo",
		"https://github.com/owner/repo?x=1",
		"https://github.com/owner/repo#frag",
		"owner./repo",
		"owner/.",
		"owner/..",
		"owner/a b",
		"owner/repo\\evil",
		strings.Repeat("a", 40) + "/repo",
		"owner/" + strings.Repeat("r", 101),
	}
	for _, in := range invalid {
		if _, _, _, err := ParseGitHubRepo(in); err == nil {
			t.Fatalf("ParseGitHubRepo(%q) succeeded", in)
		}
	}
}

func TestParseMarketplaceSourcesAndBadEntries(t *testing.T) {
	isolateSourceEnv(t)
	var requests atomic.Int32
	raw := marketplaceJSON(t, map[string]any{
		"name":     "Test Market",
		"owner":    map[string]any{"name": "Market Owner"},
		"metadata": map[string]any{"pluginRoot": "plugins"},
		"plugins": []any{
			map[string]any{
				"name": "local", "description": "local plugin", "version": "1.0.0",
				"category": "dev", "author": map[string]any{"name": "Alice"},
				"homepage": "https://example.com/local", "source": "./plugins/local",
			},
			map[string]any{"name": "named", "source": "named"},
			map[string]any{"name": "rooted", "source": "./plugins/rooted"},
			map[string]any{"name": "gh", "source": map[string]any{"source": "github", "repo": "other/repo", "ref": "main", "sha": "abc123"}},
			map[string]any{"name": "urlp", "source": map[string]any{"source": "url", "url": "https://github.com/url-owner/url-repo.git", "ref": "v2"}},
			map[string]any{"name": "subdir", "source": map[string]any{"source": "git-subdir", "url": "o/r", "path": "sub/dir/", "sha": "deadbeef"}},
			map[string]any{"name": "subdirurl", "source": map[string]any{"source": "git-subdir", "url": "https://github.com/o/r.git", "path": "./sub", "ref": "main"}},
			map[string]any{"name": "badhost", "source": map[string]any{"source": "url", "url": "https://gitlab.com/o/r"}},
			map[string]any{"name": "npm", "source": map[string]any{"source": "npm", "package": "x"}},
			map[string]any{"name": "escape", "source": "./../evil"},
			map[string]any{"name": "missing"},
			map[string]any{"name": "http", "homepage": "http://example.com/x", "source": "./x"},
			map[string]any{"name": "str", "author": "Bob", "source": "./x"},
		},
	})
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/repos/") {
			http.NotFound(w, r)
			return
		}
		requests.Add(1)
		if r.Header.Get("Authorization") != "" {
			t.Errorf("unexpected Authorization header")
		}
		if r.URL.Path != "/o/r/HEAD/.claude-plugin/marketplace.json" {
			http.NotFound(w, r)
			return
		}
		w.Write(raw)
	}))
	defer ts.Close()
	pointBasesAt(t, ts.URL)

	src, err := AddMarketplaceSource("https://github.com/o/r/")
	if err != nil {
		t.Fatal(err)
	}
	if src.ID != "o~r" || src.Repo != "o/r" || src.Name != "Test Market" || src.Owner != "Market Owner" {
		t.Fatalf("source = %+v", src)
	}
	if src.Plugins == nil || len(src.Plugins) != 13 {
		t.Fatalf("plugins = %+v", src.Plugins)
	}
	byName := map[string]MarketplacePlugin{}
	for _, p := range src.Plugins {
		byName[p.Name] = p
	}
	check := func(name string, ok bool, reasonContains, author, homepage string) MarketplacePlugin {
		t.Helper()
		p, exists := byName[name]
		if !exists {
			t.Fatalf("missing plugin %q", name)
		}
		if p.Installable != ok {
			t.Fatalf("%s installable = %v, want %v (reason %q)", name, p.Installable, ok, p.Reason)
		}
		if !ok && reasonContains != "" && !strings.Contains(p.Reason, reasonContains) {
			t.Fatalf("%s reason = %q, want %q", name, p.Reason, reasonContains)
		}
		if author != "" && p.Author != author {
			t.Fatalf("%s author = %q, want %q", name, p.Author, author)
		}
		if p.Homepage != homepage {
			t.Fatalf("%s homepage = %q, want %q", name, p.Homepage, homepage)
		}
		return p
	}
	local := check("local", true, "", "Alice", "https://example.com/local")
	if local.Spec == nil || local.Spec.Repo != "o/r" || local.Spec.Path != "plugins/local" {
		t.Fatalf("local spec = %+v", local.Spec)
	}
	named := check("named", true, "", "", "")
	if named.Spec == nil || named.Spec.Path != "plugins/named" {
		t.Fatalf("named spec = %+v", named.Spec)
	}
	rooted := check("rooted", true, "", "", "")
	if rooted.Spec == nil || rooted.Spec.Path != "plugins/rooted" {
		t.Fatalf("rooted spec = %+v", rooted.Spec)
	}
	gh := check("gh", true, "", "", "")
	if gh.Spec == nil || gh.Spec.Repo != "other/repo" || gh.Spec.Ref != "main" || gh.Spec.SHA != "abc123" {
		t.Fatalf("gh spec = %+v", gh.Spec)
	}
	urlp := check("urlp", true, "", "", "")
	if urlp.Spec == nil || urlp.Spec.Repo != "url-owner/url-repo" || urlp.Spec.Ref != "v2" {
		t.Fatalf("urlp spec = %+v", urlp.Spec)
	}
	subdir := check("subdir", true, "", "", "")
	if subdir.Spec == nil || subdir.Spec.Repo != "o/r" || subdir.Spec.Path != "sub/dir" || subdir.Spec.SHA != "deadbeef" {
		t.Fatalf("subdir spec = %+v", subdir.Spec)
	}
	subdirurl := check("subdirurl", true, "", "", "")
	if subdirurl.Spec == nil || subdirurl.Spec.Repo != "o/r" || subdirurl.Spec.Path != "sub" || subdirurl.Spec.Ref != "main" {
		t.Fatalf("subdirurl spec = %+v", subdirurl.Spec)
	}
	check("badhost", false, "host", "", "")
	check("npm", false, "unsupported source type", "", "")
	check("escape", false, "unsafe", "", "")
	check("missing", false, "missing source", "", "")
	check("http", true, "", "", "")
	check("str", true, "", "Bob", "")
	if requests.Load() != 1 {
		t.Fatalf("fetch requests = %d", requests.Load())
	}
}

func TestSourceListNeverUsesNetwork(t *testing.T) {
	isolateSourceEnv(t)
	var requests atomic.Int32
	var raw []byte
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/repos/") {
			http.NotFound(w, r)
			return
		}
		requests.Add(1)
		w.Write(raw)
	}))
	defer ts.Close()
	pointBasesAt(t, ts.URL)
	raw = marketplaceJSON(t, map[string]any{
		"name": "M", "owner": map[string]any{"name": "O"},
		"plugins": []any{map[string]any{"name": "a", "source": "./a"}},
	})
	if _, err := AddMarketplaceSource("o/r"); err != nil {
		t.Fatal(err)
	}
	before := requests.Load()
	list, err := ListMarketplaceSources()
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 || list[0].ID != "o~r" || list[0].Plugins[0].Name != "a" {
		t.Fatalf("list = %+v", list)
	}
	if requests.Load() != before {
		t.Fatal("listing saved sources must not use the network")
	}
}

func TestMarketplaceFetchFailures(t *testing.T) {
	t.Run("no marketplace", func(t *testing.T) {
		isolateSourceEnv(t)
		ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.NotFound(w, r) }))
		defer ts.Close()
		pointBasesAt(t, ts.URL)
		if _, err := AddMarketplaceSource("o/r"); !errors.Is(err, ErrMarketplaceNotFound) {
			t.Fatalf("err = %v, want ErrMarketplaceNotFound", err)
		}
	})
	t.Run("unreachable", func(t *testing.T) {
		isolateSourceEnv(t)
		ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusInternalServerError)
		}))
		defer ts.Close()
		pointBasesAt(t, ts.URL)
		if _, err := AddMarketplaceSource("o/r"); !errors.Is(err, ErrMarketplaceUnreachable) {
			t.Fatalf("err = %v, want ErrMarketplaceUnreachable", err)
		}
	})
	t.Run("unreadable", func(t *testing.T) {
		isolateSourceEnv(t)
		ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			fmt.Fprint(w, "{not json")
		}))
		defer ts.Close()
		pointBasesAt(t, ts.URL)
		if _, err := AddMarketplaceSource("o/r"); !errors.Is(err, ErrMarketplaceUnreadable) {
			t.Fatalf("err = %v, want ErrMarketplaceUnreadable", err)
		}
	})
	t.Run("oversize", func(t *testing.T) {
		isolateSourceEnv(t)
		old := marketplaceJSONMaxBytes
		marketplaceJSONMaxBytes = 64
		t.Cleanup(func() { marketplaceJSONMaxBytes = old })
		ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			fmt.Fprint(w, `{"name":"M","plugins":[],"padding":"`+strings.Repeat("x", 100)+`"}`)
		}))
		defer ts.Close()
		pointBasesAt(t, ts.URL)
		if _, err := AddMarketplaceSource("o/r"); !errors.Is(err, ErrMarketplaceUnreadable) {
			t.Fatalf("err = %v, want ErrMarketplaceUnreadable", err)
		}
	})
	t.Run("too many plugins", func(t *testing.T) {
		isolateSourceEnv(t)
		var b strings.Builder
		b.WriteString(`{"name":"M","plugins":[`)
		for i := 0; i <= marketplaceMaxPlugins; i++ {
			if i > 0 {
				b.WriteByte(',')
			}
			fmt.Fprintf(&b, `{"name":"p%d"}`, i)
		}
		b.WriteString(`]}`)
		body := b.String()
		ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			io.WriteString(w, body)
		}))
		defer ts.Close()
		pointBasesAt(t, ts.URL)
		if _, err := AddMarketplaceSource("o/r"); !errors.Is(err, ErrMarketplaceUnreadable) {
			t.Fatalf("err = %v, want ErrMarketplaceUnreadable", err)
		}
	})
	t.Run("redirect to another host refused", func(t *testing.T) {
		isolateSourceEnv(t)
		ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, "https://evil.example/marketplace.json", http.StatusFound)
		}))
		defer ts.Close()
		pointBasesAt(t, ts.URL)
		if _, err := AddMarketplaceSource("o/r"); !errors.Is(err, ErrMarketplaceUnreachable) {
			t.Fatalf("err = %v, want ErrMarketplaceUnreachable", err)
		}
	})
}

func TestExtractArchiveSafetyAndInstallErrors(t *testing.T) {
	cases := []struct {
		name    string
		entries func(t *testing.T) []testZipEntry
		want    error
		setup   func(t *testing.T)
	}{
		{
			name: "path traversal",
			entries: func(t *testing.T) []testZipEntry {
				return []testZipEntry{
					{Name: "repo-HEAD/plugins/evil/../../escape.txt", Content: "x"},
				}
			},
			want: ErrArchiveInvalid,
		},
		{
			name: "absolute path",
			entries: func(t *testing.T) []testZipEntry {
				return []testZipEntry{
					{Name: "/escape.txt", Content: "x"},
				}
			},
			want: ErrArchiveInvalid,
		},
		{
			name: "symlink",
			entries: func(t *testing.T) []testZipEntry {
				return []testZipEntry{
					{Name: "repo-HEAD/plugins/evil/link", Content: "target", Mode: os.ModeSymlink | 0o777},
				}
			},
			want: ErrArchiveInvalid,
		},
		{
			name: "special file",
			entries: func(t *testing.T) []testZipEntry {
				return []testZipEntry{
					{Name: "repo-HEAD/plugins/evil/fifo", Content: "", Mode: os.ModeNamedPipe | 0o600},
				}
			},
			want: ErrArchiveInvalid,
		},
		{
			name: "part ending in a space",
			entries: func(t *testing.T) []testZipEntry {
				return []testZipEntry{
					{Name: "repo-HEAD/plugins/evil/.. /commands/a.md", Content: "x"},
				}
			},
			want: ErrArchiveInvalid,
		},
		{
			name: "case-insensitive collision",
			entries: func(t *testing.T) []testZipEntry {
				return []testZipEntry{
					{Name: "repo-HEAD/plugins/evil/A.txt", Content: "one"},
					{Name: "repo-HEAD/plugins/evil/a.txt", Content: "two"},
				}
			},
			want: ErrArchiveInvalid,
		},
		{
			name: "no loadable content",
			entries: func(t *testing.T) []testZipEntry {
				return []testZipEntry{
					{Name: "repo-HEAD/plugins/evil/README.md", Content: "readme"},
				}
			},
			want: ErrArchiveInvalid,
		},
		{
			name: "extracted size limit",
			setup: func(t *testing.T) {
				old := marketplaceExtractMaxBytes
				marketplaceExtractMaxBytes = 10
				t.Cleanup(func() { marketplaceExtractMaxBytes = old })
			},
			entries: func(t *testing.T) []testZipEntry {
				return []testZipEntry{
					{Name: "repo-HEAD/plugins/evil/commands/a.md", Content: strings.Repeat("x", 11)},
				}
			},
			want: ErrArchiveInvalid,
		},
		{
			name: "extracted file count limit",
			setup: func(t *testing.T) {
				old := marketplaceExtractMaxFiles
				marketplaceExtractMaxFiles = 1
				t.Cleanup(func() { marketplaceExtractMaxFiles = old })
			},
			entries: func(t *testing.T) []testZipEntry {
				return []testZipEntry{
					{Name: "repo-HEAD/plugins/evil/commands/a.md", Content: "a"},
					{Name: "repo-HEAD/plugins/evil/commands/b.md", Content: "b"},
				}
			},
			want: ErrArchiveInvalid,
		},
		{
			name: "compressed archive limit",
			setup: func(t *testing.T) {
				old := marketplaceArchiveMaxBytes
				marketplaceArchiveMaxBytes = 10
				t.Cleanup(func() { marketplaceArchiveMaxBytes = old })
			},
			entries: func(t *testing.T) []testZipEntry {
				return []testZipEntry{
					{Name: "repo-HEAD/plugins/evil/commands/a.md", Content: "hello world"},
				}
			},
			want: ErrArchiveInvalid,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			isolateSourceEnv(t)
			if tc.setup != nil {
				tc.setup(t)
			}
			archive := buildTestZip(t, tc.entries(t))
			ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if strings.HasSuffix(r.URL.Path, "marketplace.json") {
					w.Write(marketplaceJSON(t, map[string]any{
						"name": "M",
						"plugins": []any{
							map[string]any{"name": "evil", "source": "./plugins/evil"},
						},
					}))
					return
				}
				if r.URL.Path == "/o/r/zip/HEAD" {
					w.Write(archive)
					return
				}
				http.NotFound(w, r)
			}))
			defer ts.Close()
			pointBasesAt(t, ts.URL)
			if _, err := AddMarketplaceSource("o/r"); err != nil {
				t.Fatal(err)
			}
			project := t.TempDir()
			_, err := InstallMarketplacePlugin("o~r", "evil", project)
			if !errors.Is(err, tc.want) {
				t.Fatalf("err = %v, want %v", err, tc.want)
			}
			root, _ := MarketRoot()
			if _, statErr := os.Stat(filepath.Join(root, "evil")); !errors.Is(statErr, os.ErrNotExist) {
				t.Fatalf("failed install left target behind: %v", statErr)
			}
			if _, statErr := os.Stat(filepath.Join(root, "escape.txt")); !errors.Is(statErr, os.ErrNotExist) {
				t.Fatalf("archive escaped: %v", statErr)
			}
			if parentEscape, statErr := os.Stat(filepath.Join(filepath.Dir(root), "escape.txt")); statErr == nil {
				_ = os.Remove(parentEscape.Name())
				t.Fatalf("archive escaped to parent")
			}
		})
	}
	t.Run("archive redirect to another host refused", func(t *testing.T) {
		isolateSourceEnv(t)
		ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if strings.HasSuffix(r.URL.Path, "marketplace.json") {
				w.Write(marketplaceJSON(t, map[string]any{
					"name": "M",
					"plugins": []any{
						map[string]any{"name": "evil", "source": "./plugins/evil"},
					},
				}))
				return
			}
			http.Redirect(w, r, "https://evil.example/archive.zip", http.StatusFound)
		}))
		defer ts.Close()
		pointBasesAt(t, ts.URL)
		if _, err := AddMarketplaceSource("o/r"); err != nil {
			t.Fatal(err)
		}
		_, err := InstallMarketplacePlugin("o~r", "evil", t.TempDir())
		if !errors.Is(err, ErrArchiveUnreachable) {
			t.Fatalf("err = %v, want ErrArchiveUnreachable", err)
		}
	})
}

func TestInstallTrustUpdateUninstall(t *testing.T) {
	pluginHome := isolateSourceEnv(t)
	var mu sync.Mutex
	var archive []byte
	buildVersion := func(v string) []byte {
		manifest := fmt.Sprintf(`{"name":"alpha","description":"alpha plugin","version":"%s"}`, v)
		commands := map[string]string{"hello.md": "---\ndescription: hello\n---\nHello"}
		if v == "v2" {
			commands = map[string]string{"hello.md": "---\ndescription: hello\n---\nHello v2", "extra.md": "extra"}
		}
		entries := []testZipEntry{
			{Name: "repo-HEAD/plugins/alpha/.claude-plugin/plugin.json", Content: manifest},
			{Name: "repo-HEAD/plugins/alpha/skills/hi/SKILL.md", Content: "hi"},
			{Name: "repo-HEAD/plugins/alpha/agents/helper.md", Content: "helper"},
			{Name: "repo-HEAD/plugins/alpha/hooks/hooks.json", Content: `{"hooks":{"PreToolUse":[{"matcher":"Bash","hooks":[{"type":"command","command":"echo hook"}]}]}}`},
			{Name: "repo-HEAD/plugins/alpha/.mcp.json", Content: `{"mcpServers":{"srv":{"command":"node"}}}`},
		}
		for name, body := range commands {
			entries = append(entries, testZipEntry{Name: "repo-HEAD/plugins/alpha/commands/" + name, Content: body})
		}
		entries = append(entries, testZipEntry{Name: "repo-HEAD/plugins/beta/commands/cmd.md", Content: "cmd"})
		return buildTestZip(t, entries)
	}
	archive = buildVersion("1.0.0")
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "marketplace.json") {
			w.Write(marketplaceJSON(t, map[string]any{
				"name": "M", "owner": map[string]any{"name": "O"},
				"plugins": []any{
					map[string]any{"name": "alpha", "description": "alpha plugin", "version": "1.0.0", "source": "./plugins/alpha"},
					map[string]any{"name": "beta", "description": "beta plugin", "version": "1.0.0", "source": "./plugins/beta"},
					map[string]any{"name": "minimal", "description": "minimal plugin", "version": "3.0.0", "source": "./plugins/minimal"},
				},
			}))
			return
		}
		if strings.HasPrefix(r.URL.Path, "/o/r/zip/") {
			mu.Lock()
			data := archive
			mu.Unlock()
			w.Write(data)
			return
		}
		http.NotFound(w, r)
	}))
	defer ts.Close()
	pointBasesAt(t, ts.URL)

	if _, err := AddMarketplaceSource("o/r"); err != nil {
		t.Fatal(err)
	}
	project := t.TempDir()

	p, err := InstallMarketplacePlugin("o~r", "alpha", project)
	if err != nil {
		t.Fatal(err)
	}
	if p.Name != "alpha" || p.Version != "1.0.0" || p.Source != "o~r" || !p.Enabled || p.Trusted {
		t.Fatalf("installed plugin = %+v", p)
	}
	if strings.Join(p.CommandNames, ",") != "hello" || strings.Join(p.SkillNames, ",") != "hi" ||
		strings.Join(p.AgentNames, ",") != "helper" || strings.Join(p.HookCommands, ",") != "echo hook" ||
		strings.Join(p.MCPServers, ",") != "srv" {
		t.Fatalf("plugin contents = %+v", p)
	}
	root := pluginHome
	if _, err := os.Stat(filepath.Join(root, "alpha", "commands", "hello.md")); err != nil {
		t.Fatalf("installed files missing: %v", err)
	}
	if got := PluginCommands(project); len(got) != 0 {
		t.Fatalf("untrusted plugin commands loaded: %+v", got)
	}
	if err := SetTrusted(project, "alpha", true); err != nil {
		t.Fatal(err)
	}
	found := DiscoverClaude(project)
	if len(found) != 1 || !found[0].Trusted {
		t.Fatalf("trusted discovery = %+v", found)
	}
	if got := PluginCommands(project); len(got) != 1 || got[0].Name != "alpha" {
		t.Fatalf("trusted plugin commands = %+v", got)
	}

	other := t.TempDir()
	if got := PluginCommands(other); len(got) != 1 || got[0].Name != "alpha" {
		t.Fatalf("an added plugin must load in every project: %+v", got)
	}

	mu.Lock()
	archive = buildVersion("v2")
	mu.Unlock()
	p2, err := InstallMarketplacePlugin("o~r", "alpha", project)
	if err != nil {
		t.Fatal(err)
	}
	if p2.Version != "v2" || p2.Trusted {
		t.Fatalf("updated plugin = %+v", p2)
	}
	if strings.Join(p2.CommandNames, ",") != "extra,hello" {
		t.Fatalf("updated command names = %v", p2.CommandNames)
	}
	found = DiscoverClaude(project)
	if len(found) != 1 || found[0].Trusted {
		t.Fatalf("updated plugin must become untrusted: %+v", found)
	}
	if got := PluginCommands(project); len(got) != 0 {
		t.Fatalf("updated plugin commands loaded without new trust: %+v", got)
	}

	if got := PluginCommands(other); len(got) != 0 {
		t.Fatalf("an update must end trust in every project: %+v", got)
	}
	if err := SetTrusted(other, "alpha", true); err != nil {
		t.Fatal(err)
	}

	if err := UninstallMarketplacePlugin("o~r", "alpha", project); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "alpha")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("plugin folder still exists: %v", err)
	}
	if got := DiscoverClaude(project); len(got) != 0 {
		t.Fatalf("plugin still discovered: %+v", got)
	}
	trustedEntries, err := loadSharedTrust()
	if err != nil {
		t.Fatal(err)
	}
	if len(trustedEntries) != 0 {
		t.Fatalf("trust entries were not removed: %+v", trustedEntries)
	}

	if _, err := InstallMarketplacePlugin("o~r", "beta", project); err != nil {
		t.Fatal(err)
	}
	if err := DeleteMarketplaceSource("o~r"); err != nil {
		t.Fatal(err)
	}
	if err := UninstallMarketplacePlugin("o~r", "beta", project); err != nil {
		t.Fatalf("uninstall after source removal: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "beta")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("beta folder still exists: %v", err)
	}
}

func TestInstallMinimalManifestAndNameClash(t *testing.T) {
	pluginHome := isolateSourceEnv(t)
	archive := buildTestZip(t, []testZipEntry{
		{Name: "repo-HEAD/plugins/minimal/commands/cmd.md", Content: "---\ndescription: cmd\n---\nrun"},
	})
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "marketplace.json") {
			w.Write(marketplaceJSON(t, map[string]any{
				"name": "M",
				"plugins": []any{
					map[string]any{"name": "minimal", "description": "minimal plugin", "version": "3.0.0", "source": "./plugins/minimal"},
					map[string]any{"name": "clash", "source": "./plugins/clash"},
				},
			}))
			return
		}
		if strings.HasPrefix(r.URL.Path, "/o/r/zip/") {
			w.Write(archive)
			return
		}
		http.NotFound(w, r)
	}))
	defer ts.Close()
	pointBasesAt(t, ts.URL)
	if _, err := AddMarketplaceSource("o/r"); err != nil {
		t.Fatal(err)
	}
	project := t.TempDir()
	p, err := InstallMarketplacePlugin("o~r", "minimal", project)
	if err != nil {
		t.Fatal(err)
	}
	if p.Name != "minimal" || p.Version != "3.0.0" || p.Description != "minimal plugin" {
		t.Fatalf("minimal plugin view = %+v", p)
	}
	data, err := os.ReadFile(filepath.Join(pluginHome, "minimal", ".claude-plugin", "plugin.json"))
	if err != nil {
		t.Fatal(err)
	}
	var manifest struct {
		Name        string `json:"name"`
		Description string `json:"description"`
		Version     string `json:"version"`
	}
	if err := json.Unmarshal(data, &manifest); err != nil {
		t.Fatal(err)
	}
	if manifest.Name != "minimal" || manifest.Description != "minimal plugin" || manifest.Version != "3.0.0" {
		t.Fatalf("minimal manifest = %+v", manifest)
	}

	writeClaudeFile(t, filepath.Join(project, ".claude", "plugins", "clash", ".claude-plugin", "plugin.json"), `{"name":"clash"}`)
	if _, err := InstallMarketplacePlugin("o~r", "clash", project); !errors.Is(err, ErrPluginNameClash) {
		t.Fatalf("err = %v, want ErrPluginNameClash", err)
	}
	data, err = os.ReadFile(filepath.Join(pluginHome, ".sources", "installed.json"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), `"clash"`) {
		t.Fatalf("clashing install wrote a record: %s", data)
	}
}

func TestInstallIgnoresOtherFoldersAndKeepsChosenName(t *testing.T) {
	isolateSourceEnv(t)
	project := t.TempDir()
	hooks := make([]map[string]any, 0, 150)
	for i := range 150 {
		hooks = append(hooks, map[string]any{"type": "command", "command": fmt.Sprintf("run-%03d", i)})
	}
	hooksJSON, err := json.Marshal(map[string]any{"hooks": map[string]any{"PreToolUse": []any{map[string]any{"hooks": hooks}}}})
	if err != nil {
		t.Fatal(err)
	}
	archive := buildTestZip(t, []testZipEntry{
		{Name: "repo-HEAD/docs/link", Content: "../README.md", Mode: os.ModeSymlink | 0o777},
		{Name: "repo-HEAD/plugins/good/.claude-plugin/plugin.json", Content: `{"name":"something-else","version":"2.0.0"}`},
		{Name: "repo-HEAD/plugins/good/hooks/hooks.json", Content: string(hooksJSON)},
	})
	doc := marketplaceJSON(t, map[string]any{"name": "m", "plugins": []any{map[string]any{"name": "good", "source": "./plugins/good"}}})
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "marketplace.json") {
			_, _ = w.Write(doc)
			return
		}
		_, _ = w.Write(archive)
	}))
	defer ts.Close()
	pointBasesAt(t, ts.URL)
	if _, err := AddMarketplaceSource("o/r"); err != nil {
		t.Fatal(err)
	}
	p, err := InstallMarketplacePlugin("o~r", "good", project)
	if err != nil {
		t.Fatal(err)
	}
	if p.Name != "good" || p.Version != "2.0.0" || p.Trusted {
		t.Fatalf("installed as %q %q trusted=%v", p.Name, p.Version, p.Trusted)
	}
	if len(p.HookCommands) != 150 {
		t.Fatalf("hook commands shown = %d, want all 150", len(p.HookCommands))
	}
	if err := UninstallMarketplacePlugin("o~r", p.Name, project); err != nil {
		t.Fatal(err)
	}
}

func TestAddedPluginTrustHoldsInEveryProject(t *testing.T) {
	pluginHome := isolateSourceEnv(t)
	for _, name := range []string{"mine", "shadow"} {
		writeClaudeFile(t, filepath.Join(pluginHome, name, ".claude-plugin", "plugin.json"), `{"name":"`+name+`"}`)
		if err := setEnabled(pluginHome, name, true); err != nil {
			t.Fatal(err)
		}
	}
	first, second := t.TempDir(), t.TempDir()
	trusted := func(project, name string) bool {
		t.Helper()
		for _, p := range DiscoverClaude(project) {
			if p.Name == name {
				return p.Trusted
			}
		}
		t.Fatalf("plugin %s not found", name)
		return false
	}

	// Trust saved per project by an earlier version holds there only.
	var mine ClaudePlugin
	for _, p := range DiscoverClaude(first) {
		if p.Name == "mine" {
			mine = p
		}
	}
	if !mine.Shared {
		t.Fatal("a plugin in the user's plugin folder must be shared")
	}
	for _, project := range []string{first, second} {
		path, err := trustPath(project)
		if err != nil {
			t.Fatal(err)
		}
		if err := writeTrustDocAtomic(path, trustDoc{Trusted: []trustEntry{{Dir: mine.Dir, Name: "mine", Digest: PluginDigest(mine)}}}); err != nil {
			t.Fatal(err)
		}
	}
	third := t.TempDir()
	if !trusted(first, "mine") || trusted(third, "mine") {
		t.Fatal("earlier trust must keep working, and only where it was given")
	}

	// Off in one project is off in all of them.
	if err := SetTrusted(third, "mine", false); err != nil {
		t.Fatal(err)
	}
	if trusted(first, "mine") || trusted(second, "mine") {
		t.Fatal("turning it off must end trust in every project")
	}
	if err := SetTrusted(first, "mine", true); err != nil {
		t.Fatal(err)
	}
	if !trusted(second, "mine") {
		t.Fatal("turning it on must hold in every project")
	}

	// A project's own plugin with the name of a trusted one gains nothing.
	if err := SetTrusted(first, "shadow", true); err != nil {
		t.Fatal(err)
	}
	own := filepath.Join(second, ".claude", "plugins", "shadow")
	writeClaudeFile(t, filepath.Join(own, ".claude-plugin", "plugin.json"), `{"name":"shadow"}`)
	if trusted(second, "shadow") {
		t.Fatal("a plugin in a project must not use the trust of the user's plugin")
	}
	if err := SetTrusted(second, "shadow", true); err != nil {
		t.Fatal(err)
	}
	if !trusted(second, "shadow") || !trusted(first, "shadow") {
		t.Fatal("trust of the project's plugin must be kept for that project")
	}
	shared, err := loadSharedTrust()
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range shared {
		if canonicalPath(e.Dir) == canonicalPath(own) {
			t.Fatal("a project's plugin must never be trusted for every project")
		}
	}
}
