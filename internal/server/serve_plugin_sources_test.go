package server

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/nemuio-o/createcode/internal/plugin"
)

type zipEntrySpec struct {
	name    string
	content string
}

func makePluginArchive(t *testing.T, entries []zipEntrySpec) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, e := range entries {
		w, err := zw.Create(e.name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(e.content)); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func getJSONMap(t *testing.T, method, rawURL, body, token string) (int, map[string]any, string) {
	t.Helper()
	var reader *strings.Reader
	if body != "" {
		reader = strings.NewReader(body)
	} else {
		reader = strings.NewReader("")
	}
	req, err := http.NewRequest(method, rawURL, reader)
	if err != nil {
		t.Fatal(err)
	}
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	data := new(bytes.Buffer)
	if _, err := data.ReadFrom(resp.Body); err != nil {
		t.Fatal(err)
	}
	var parsed map[string]any
	_ = json.Unmarshal(data.Bytes(), &parsed)
	return resp.StatusCode, parsed, data.String()
}

func getSkillNames(t *testing.T, base, dir string) []string {
	t.Helper()
	resp, err := http.Get(base + "/api/v1/skills?cwd=" + dir)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var page struct {
		Items []struct {
			Name string `json:"Name"`
		} `json:"items"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&page); err != nil {
		t.Fatal(err)
	}
	out := make([]string, 0, len(page.Items))
	for _, item := range page.Items {
		out = append(out, item.Name)
	}
	return out
}

func TestPluginSourcesEndpointEndToEnd(t *testing.T) {
	isolateHomeDir(t)
	t.Setenv("CREATECODE_PLUGIN_HOME", t.TempDir())
	t.Setenv("CREATECODE_PLUGIN_ROOTS", "")

	var mu sync.Mutex
	var archiveV1, archiveV2 []byte
	alphaManifest := func(version string) string {
		return `{"name":"alpha","description":"alpha plugin","version":"` + version + `"}`
	}
	buildAlpha := func(version string, extraCommand string) []byte {
		entries := []zipEntrySpec{
			{name: "repo-HEAD/plugins/alpha/.claude-plugin/plugin.json", content: alphaManifest(version)},
			{name: "repo-HEAD/plugins/alpha/commands/hello.md", content: "---\ndescription: hello\n---\nHello"},
			{name: "repo-HEAD/plugins/alpha/skills/hi/SKILL.md", content: "hi"},
			{name: "repo-HEAD/plugins/alpha/agents/helper.md", content: "helper"},
			{name: "repo-HEAD/plugins/alpha/hooks/hooks.json", content: `{"hooks":{"PreToolUse":[{"matcher":"Bash","hooks":[{"type":"command","command":"echo hook"}]}]}}`},
			{name: "repo-HEAD/plugins/alpha/.mcp.json", content: `{"mcpServers":{"srv":{"command":"node"}}}`},
		}
		if extraCommand != "" {
			entries = append(entries, zipEntrySpec{name: "repo-HEAD/plugins/alpha/commands/" + extraCommand, content: "extra"})
		}
		entries = append(entries, zipEntrySpec{
			name: "repo-HEAD/plugins/beta/commands/cmd.md", content: "---\ndescription: cmd\n---\nrun",
		})
		return makePluginArchive(t, entries)
	}
	archiveV1 = buildAlpha("1.0.0", "")
	archiveV2 = buildAlpha("2.0.0", "extra.md")
	marketplace := map[string]any{
		"name":  "Test Market",
		"owner": map[string]any{"name": "Owner"},
		"plugins": []any{
			map[string]any{
				"name": "alpha", "description": "alpha plugin", "version": "1.0.0",
				"category": "tools", "author": map[string]any{"name": "Alice"},
				"homepage": "https://example.com/alpha", "source": "./plugins/alpha",
			},
			map[string]any{
				"name": "beta", "description": "beta plugin", "version": "1.0.0",
				"homepage": "http://example.com/beta", "source": "./plugins/beta",
			},
			map[string]any{
				"name": "clash", "source": "./plugins/clash",
			},
			map[string]any{
				"name": "badnpm", "source": map[string]any{"source": "npm", "package": "x"},
			},
		},
	}
	marketplaceBytes, err := json.Marshal(marketplace)
	if err != nil {
		t.Fatal(err)
	}
	var rawRequests atomic.Int32
	pluginServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "marketplace.json") {
			rawRequests.Add(1)
			if strings.Contains(r.URL.Path, "/o/none/") {
				http.NotFound(w, r)
				return
			}
			if strings.Contains(r.URL.Path, "/o/bad/") {
				w.WriteHeader(http.StatusInternalServerError)
				return
			}
			if strings.Contains(r.URL.Path, "/o/invalid/") {
				w.Write([]byte("{not json"))
				return
			}
			w.Write(marketplaceBytes)
			return
		}
		mu.Lock()
		data := archiveV1
		mu.Unlock()
		switch r.URL.Path {
		case "/o/r/zip/HEAD":
			w.Write(data)
			return
		default:
			http.NotFound(w, r)
		}
	}))
	defer pluginServer.Close()
	oldRaw := plugin.SourceRawBaseURL
	oldCodeload := plugin.SourceCodeloadBaseURL
	oldAPI := plugin.SourceAPIBaseURL
	plugin.SourceRawBaseURL = pluginServer.URL
	plugin.SourceCodeloadBaseURL = pluginServer.URL
	plugin.SourceAPIBaseURL = pluginServer.URL
	t.Cleanup(func() {
		plugin.SourceRawBaseURL = oldRaw
		plugin.SourceCodeloadBaseURL = oldCodeload
		plugin.SourceAPIBaseURL = oldAPI
	})

	s := newTestServer(t, 2, time.Second)
	ts := httptest.NewServer(s.handler())
	defer ts.Close()
	base := ts.URL

	status, body, raw := getJSONMap(t, http.MethodGet, base+"/api/v1/plugins/sources", "", "")
	if status != http.StatusOK {
		t.Fatalf("GET sources status = %d: %s", status, raw)
	}
	sources, ok := body["sources"].([]any)
	if !ok || len(sources) != 0 {
		t.Fatalf("initial sources = %s", raw)
	}
	if rawRequests.Load() != 0 {
		t.Fatalf("GET sources made %d requests", rawRequests.Load())
	}

	status, _, raw = getJSONMap(t, http.MethodPost, base+"/api/v1/plugins/sources", `{"repo":"not a repo"}`, "")
	if status != http.StatusBadRequest {
		t.Fatalf("invalid repo status = %d: %s", status, raw)
	}

	status, body, raw = getJSONMap(t, http.MethodPost, base+"/api/v1/plugins/sources", `{"repo":"https://github.com/o/r"}`, "")
	if status != http.StatusCreated {
		t.Fatalf("POST source status = %d: %s", status, raw)
	}
	if body["id"] != "o~r" || body["repo"] != "o/r" || body["name"] != "Test Market" || body["owner"] != "Owner" {
		t.Fatalf("source response = %s", raw)
	}
	if strings.Contains(raw, "http://example.com/beta") {
		t.Fatalf("http homepage must be omitted: %s", raw)
	}
	if !strings.Contains(raw, "https://example.com/alpha") {
		t.Fatalf("https homepage missing: %s", raw)
	}
	plugins, ok := body["plugins"].([]any)
	if !ok || len(plugins) != 4 {
		t.Fatalf("source plugins = %s", raw)
	}
	badNap, _ := plugins[3].(map[string]any)
	if badNap["installable"] != false || badNap["reason"] == "" || badNap["installed"] != false {
		t.Fatalf("non-installable plugin = %+v", badNap)
	}

	before := rawRequests.Load()
	status, body, raw = getJSONMap(t, http.MethodGet, base+"/api/v1/plugins/sources", "", "")
	if status != http.StatusOK {
		t.Fatalf("second GET sources status = %d: %s", status, raw)
	}
	if rawRequests.Load() != before {
		t.Fatal("GET sources must not use the network")
	}
	sources, _ = body["sources"].([]any)
	if len(sources) != 1 {
		t.Fatalf("sources = %s", raw)
	}

	status, _, raw = getJSONMap(t, http.MethodPost, base+"/api/v1/plugins/sources", `{"repo":"o/r"}`, "")
	if status != http.StatusConflict {
		t.Fatalf("duplicate source status = %d: %s", status, raw)
	}
	status, _, raw = getJSONMap(t, http.MethodPost, base+"/api/v1/plugins/sources", `{"repo":"o/none"}`, "")
	if status != http.StatusNotFound || !strings.Contains(raw, "nothing to add") {
		t.Fatalf("missing marketplace status = %d: %s", status, raw)
	}
	status, _, raw = getJSONMap(t, http.MethodPost, base+"/api/v1/plugins/sources", `{"repo":"o/bad"}`, "")
	if status != http.StatusBadGateway {
		t.Fatalf("unreachable status = %d: %s", status, raw)
	}
	status, _, raw = getJSONMap(t, http.MethodPost, base+"/api/v1/plugins/sources", `{"repo":"o/invalid"}`, "")
	if status != http.StatusUnprocessableEntity {
		t.Fatalf("unreadable status = %d: %s", status, raw)
	}

	before = rawRequests.Load()
	status, body, raw = getJSONMap(t, http.MethodPost, base+"/api/v1/plugins/sources/o~r/refresh", "", "")
	if status != http.StatusOK || body["id"] != "o~r" {
		t.Fatalf("refresh status = %d: %s", status, raw)
	}
	if rawRequests.Load() != before+1 {
		t.Fatalf("refresh requests = %d, want %d", rawRequests.Load(), before+1)
	}

	dir := t.TempDir()
	installURL := base + "/api/v1/plugins/sources/o~r/plugins/alpha/install?cwd=" + dir
	status, body, raw = getJSONMap(t, http.MethodPost, installURL, "", "")
	if status != http.StatusOK {
		t.Fatalf("install status = %d: %s", status, raw)
	}
	if body["name"] != "alpha" || body["source"] != "o~r" || body["trusted"] != false || body["enabled"] != true {
		t.Fatalf("installed view = %s", raw)
	}
	if ns, _ := body["commandNames"].([]any); len(ns) != 1 || ns[0] != "hello" {
		t.Fatalf("commandNames = %v", body["commandNames"])
	}
	if ns, _ := body["skillNames"].([]any); len(ns) != 1 || ns[0] != "hi" {
		t.Fatalf("skillNames = %v", body["skillNames"])
	}
	if ns, _ := body["agentNames"].([]any); len(ns) != 1 || ns[0] != "helper" {
		t.Fatalf("agentNames = %v", body["agentNames"])
	}
	if ns, _ := body["hookCommands"].([]any); len(ns) != 1 || ns[0] != "echo hook" {
		t.Fatalf("hookCommands = %v", body["hookCommands"])
	}
	if ns, _ := body["mcpServers"].([]any); len(ns) != 1 || ns[0] != "srv" {
		t.Fatalf("mcpServers = %v", body["mcpServers"])
	}

	pluginsList := getPlugins(t, base+"/api/v1/plugins?cwd="+dir)
	if len(pluginsList) != 1 || pluginsList[0].Name != "alpha" || pluginsList[0].Trusted {
		t.Fatalf("plugins after install = %+v", pluginsList)
	}
	if cmds := getCommands(t, base, dir); len(cmds) != 0 {
		t.Fatalf("untrusted plugin commands loaded: %v", cmds)
	}
	if names := getSkillNames(t, base, dir); len(names) != 0 {
		t.Fatalf("untrusted plugin skills loaded: %v", names)
	}

	// Trust through the existing plugins endpoint.
	status, _, raw = getJSONMap(t, http.MethodPut, base+"/api/v1/plugins?cwd="+dir, `{"name":"alpha","trusted":true}`, "")
	if status != http.StatusOK {
		t.Fatalf("trust status = %d: %s", status, raw)
	}
	pluginsList = getPlugins(t, base+"/api/v1/plugins?cwd="+dir)
	if len(pluginsList) != 1 || !pluginsList[0].Trusted {
		t.Fatalf("plugins after trust = %+v", pluginsList)
	}
	if cmds := getCommands(t, base, dir); cmds["alpha:hello"] != "plugin:alpha" {
		t.Fatalf("trusted commands = %v", cmds)
	}
	foundSkill := false
	for _, name := range getSkillNames(t, base, dir) {
		if name == "alpha:hi" {
			foundSkill = true
		}
	}
	if !foundSkill {
		t.Fatal("trusted plugin skill was not loaded")
	}

	// Update: reinstall the same source/plugin, trust must drop.
	mu.Lock()
	archiveV1 = archiveV2
	mu.Unlock()
	status, body, raw = getJSONMap(t, http.MethodPost, installURL, "", "")
	if status != http.StatusOK || body["version"] != "2.0.0" || body["trusted"] != false {
		t.Fatalf("update status = %d: %s", status, raw)
	}
	pluginsList = getPlugins(t, base+"/api/v1/plugins?cwd="+dir)
	if len(pluginsList) != 1 || pluginsList[0].Trusted {
		t.Fatalf("plugin must be untrusted after update: %+v", pluginsList)
	}
	if cmds := getCommands(t, base, dir); len(cmds) != 0 {
		t.Fatalf("updated plugin commands loaded without trust: %v", cmds)
	}

	status, _, raw = getJSONMap(t, http.MethodDelete, installURL, "", "")
	if status != http.StatusOK {
		t.Fatalf("uninstall status = %d: %s", status, raw)
	}
	pluginsList = getPlugins(t, base+"/api/v1/plugins?cwd="+dir)
	if len(pluginsList) != 0 {
		t.Fatalf("plugins after uninstall = %+v", pluginsList)
	}

	// Removing a source keeps installed plugins, and uninstall still works.
	status, _, raw = getJSONMap(t, http.MethodPost, base+"/api/v1/plugins/sources/o~r/plugins/beta/install?cwd="+dir, "", "")
	if status != http.StatusOK {
		t.Fatalf("beta install status = %d: %s", status, raw)
	}
	status, _, raw = getJSONMap(t, http.MethodDelete, base+"/api/v1/plugins/sources/o~r", "", "")
	if status != http.StatusOK {
		t.Fatalf("delete source status = %d: %s", status, raw)
	}
	pluginsList = getPlugins(t, base+"/api/v1/plugins?cwd="+dir)
	if len(pluginsList) != 1 || pluginsList[0].Name != "beta" {
		t.Fatalf("installed plugin lost after source removal: %+v", pluginsList)
	}
	status, _, raw = getJSONMap(t, http.MethodDelete, base+"/api/v1/plugins/sources/o~r/plugins/beta/install?cwd="+dir, "", "")
	if status != http.StatusOK {
		t.Fatalf("uninstall after source removal status = %d: %s", status, raw)
	}
	pluginsList = getPlugins(t, base+"/api/v1/plugins?cwd="+dir)
	if len(pluginsList) != 0 {
		t.Fatalf("beta still listed: %+v", pluginsList)
	}

	// Re-add for error paths: non-installable, unknown, and name clash.
	status, _, raw = getJSONMap(t, http.MethodPost, base+"/api/v1/plugins/sources", `{"repo":"o/r"}`, "")
	if status != http.StatusCreated {
		t.Fatalf("re-add source status = %d: %s", status, raw)
	}
	status, _, raw = getJSONMap(t, http.MethodPost, base+"/api/v1/plugins/sources/o~r/plugins/badnpm/install?cwd="+dir, "", "")
	if status != http.StatusUnprocessableEntity {
		t.Fatalf("non-installable status = %d: %s", status, raw)
	}
	status, _, raw = getJSONMap(t, http.MethodPost, base+"/api/v1/plugins/sources/o~r/plugins/missing/install?cwd="+dir, "", "")
	if status != http.StatusNotFound {
		t.Fatalf("missing plugin status = %d: %s", status, raw)
	}
	clashDir := t.TempDir()
	writeServePluginFile(t, filepath.Join(clashDir, ".claude", "plugins", "alpha", ".claude-plugin", "plugin.json"), `{"name":"alpha"}`)
	status, _, raw = getJSONMap(t, http.MethodPost, base+"/api/v1/plugins/sources/o~r/plugins/alpha/install?cwd="+clashDir, "", "")
	if status != http.StatusConflict {
		t.Fatalf("name clash status = %d: %s", status, raw)
	}
}

func TestPluginSourcesChangesRequireAdmin(t *testing.T) {
	isolateHomeDir(t)
	t.Setenv("CREATECODE_PLUGIN_HOME", t.TempDir())
	t.Setenv("CREATECODE_PLUGIN_ROOTS", "")
	pluginServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Fatal("admin-blocked request must not reach the network")
	}))
	defer pluginServer.Close()
	oldRaw := plugin.SourceRawBaseURL
	oldCodeload := plugin.SourceCodeloadBaseURL
	oldAPI := plugin.SourceAPIBaseURL
	plugin.SourceRawBaseURL = pluginServer.URL
	plugin.SourceCodeloadBaseURL = pluginServer.URL
	plugin.SourceAPIBaseURL = pluginServer.URL
	t.Cleanup(func() {
		plugin.SourceRawBaseURL = oldRaw
		plugin.SourceCodeloadBaseURL = oldCodeload
		plugin.SourceAPIBaseURL = oldAPI
	})

	s := newTestServer(t, 2, time.Second)
	s.token = "root-token"
	if err := s.st.SeedAPIToken(context.Background(), "writer", "write", hashToken("write-token")); err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(s.handler())
	defer ts.Close()
	base := ts.URL

	requests := []struct {
		method string
		path   string
		body   string
	}{
		{http.MethodPost, "/api/v1/plugins/sources", `{"repo":"o/r"}`},
		{http.MethodDelete, "/api/v1/plugins/sources/o~r", ""},
		{http.MethodPost, "/api/v1/plugins/sources/o~r/refresh", ""},
		{http.MethodPost, "/api/v1/plugins/sources/o~r/plugins/alpha/install", ""},
		{http.MethodDelete, "/api/v1/plugins/sources/o~r/plugins/alpha/install", ""},
	}
	for _, req := range requests {
		status, body, raw := getJSONMap(t, req.method, base+req.path, req.body, "write-token")
		if status != http.StatusForbidden {
			t.Fatalf("%s %s status = %d, want 403: %s", req.method, req.path, status, raw)
		}
		if body["code"] != "insufficient_scope" {
			t.Fatalf("%s %s problem = %s", req.method, req.path, raw)
		}
	}
}
