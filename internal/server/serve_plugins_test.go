package server

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func writeServePluginFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

type pluginView struct {
	Name          string   `json:"name"`
	Description   string   `json:"description"`
	Version       string   `json:"version"`
	Trusted       bool     `json:"trusted"`
	Digest        string   `json:"digest"`
	Commands      int      `json:"commands"`
	Skills        int      `json:"skills"`
	Agents        int      `json:"agents"`
	Warnings      []string `json:"warnings"`
	HasHooks      bool     `json:"hasHooks"`
	HasMCPServers bool     `json:"hasMCPServers"`
}

func getPlugins(t *testing.T, url string) []pluginView {
	t.Helper()
	resp, err := http.Get(url)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var list struct {
		Items  []map[string]any `json:"items"`
		Claude []pluginView     `json:"claude"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&list); err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("plugins status = %d", resp.StatusCode)
	}
	if list.Items == nil {
		t.Fatal("items must be an array")
	}
	return list.Claude
}

func TestPluginsEndpointTrustAndCommands(t *testing.T) {
	t.Setenv("CREATECODE_PLUGIN_ROOTS", "")
	isolateHomeDir(t)
	s := newTestServer(t, 2, time.Second)
	dir := t.TempDir()
	pluginDir := filepath.Join(dir, ".claude", "plugins", "greet")
	writeServePluginFile(t, filepath.Join(pluginDir, ".claude-plugin", "plugin.json"),
		`{"name":"greet","description":"greeting plugin","version":"0.1.0"}`)
	writeServePluginFile(t, filepath.Join(pluginDir, "commands", "hello.md"), "---\ndescription: say hello\n---\nHello")
	writeServePluginFile(t, filepath.Join(pluginDir, "skills", "hi", "SKILL.md"), "hi")
	writeServePluginFile(t, filepath.Join(pluginDir, "agents", "helper.md"), "helper")
	writeServePluginFile(t, filepath.Join(pluginDir, "hooks", "hooks.json"), "{}")
	writeServePluginFile(t, filepath.Join(pluginDir, ".mcp.json"), "{}")

	ts := httptest.NewServer(s.handler())
	defer ts.Close()

	plugins := getPlugins(t, ts.URL+"/api/v1/plugins?cwd="+dir)
	if len(plugins) != 1 {
		t.Fatalf("claude plugins = %+v", plugins)
	}
	p := plugins[0]
	if p.Name != "greet" || p.Description != "greeting plugin" || p.Version != "0.1.0" {
		t.Fatalf("plugin = %+v", p)
	}
	if p.Trusted {
		t.Fatal("plugin must start untrusted")
	}
	if p.Commands != 1 || p.Skills != 1 || p.Agents != 1 || !p.HasHooks || !p.HasMCPServers {
		t.Fatalf("plugin components = %+v", p)
	}
	if p.Digest == "" {
		t.Fatal("an enabled plugin must expose its content digest")
	}
	if len(p.Warnings) != 0 {
		t.Fatalf("warnings = %v", p.Warnings)
	}

	cmds := getCommands(t, ts.URL, dir)
	if _, ok := cmds["greet:hello"]; ok {
		t.Fatal("untrusted plugin command must not appear")
	}

	put := func(body map[string]any) *http.Response {
		raw, _ := json.Marshal(body)
		req, _ := http.NewRequest(http.MethodPut, ts.URL+"/api/v1/plugins?cwd="+dir, bytes.NewReader(raw))
		req.Header.Set("Content-Type", "application/json")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		return resp
	}
	resp := put(map[string]any{"name": "greet", "trusted": true})
	var updated struct {
		Name    string `json:"name"`
		Trusted bool   `json:"trusted"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&updated); err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || updated.Name != "greet" || !updated.Trusted {
		t.Fatalf("trust update: status=%d body=%+v", resp.StatusCode, updated)
	}

	plugins = getPlugins(t, ts.URL+"/api/v1/plugins?cwd="+dir)
	if len(plugins) != 1 || !plugins[0].Trusted {
		t.Fatalf("trusted plugin = %+v", plugins)
	}
	cmds = getCommands(t, ts.URL, dir)
	c, ok := cmds["greet:hello"]
	if !ok || c != "plugin:greet" {
		t.Fatalf("plugin command = %+v", cmds)
	}

	resp = put(map[string]any{"name": "unknown", "trusted": true})
	resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("unknown plugin status = %d, want 404", resp.StatusCode)
	}
	resp = put(map[string]any{"name": "greet"})
	resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("missing trusted status = %d, want 400", resp.StatusCode)
	}
}

func TestPluginTrustRejectsChangedDigest(t *testing.T) {
	t.Setenv("CREATECODE_PLUGIN_ROOTS", "")
	isolateHomeDir(t)
	s := newTestServer(t, 2, time.Second)
	dir := t.TempDir()
	pluginDir := filepath.Join(dir, ".claude", "plugins", "alpha")
	writeServePluginFile(t, filepath.Join(pluginDir, ".claude-plugin", "plugin.json"),
		`{"name":"alpha"}`)
	writeServePluginFile(t, filepath.Join(pluginDir, "commands", "one.md"), "one")

	ts := httptest.NewServer(s.handler())
	defer ts.Close()

	plugins := getPlugins(t, ts.URL+"/api/v1/plugins?cwd="+dir)
	if len(plugins) != 1 || plugins[0].Digest == "" {
		t.Fatalf("plugin digest missing: %+v", plugins)
	}
	digest := plugins[0].Digest

	put := func(d string) *http.Response {
		raw, _ := json.Marshal(map[string]any{"name": "alpha", "trusted": true, "digest": d})
		req, _ := http.NewRequest(http.MethodPut, ts.URL+"/api/v1/plugins?cwd="+dir, bytes.NewReader(raw))
		req.Header.Set("Content-Type", "application/json")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		return resp
	}

	stale := "0000000000000000000000000000000000000000000000000000000000000000"
	resp := put(stale)
	resp.Body.Close()
	if resp.StatusCode != http.StatusConflict {
		t.Fatalf("stale digest status = %d, want 409", resp.StatusCode)
	}
	if plugins = getPlugins(t, ts.URL+"/api/v1/plugins?cwd="+dir); plugins[0].Trusted {
		t.Fatal("a stale digest must not grant trust")
	}

	resp = put(digest)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("matching digest status = %d, want 200", resp.StatusCode)
	}
	if plugins = getPlugins(t, ts.URL+"/api/v1/plugins?cwd="+dir); !plugins[0].Trusted {
		t.Fatal("a matching digest must grant trust")
	}
}

func getCommands(t *testing.T, base, dir string) map[string]string {
	t.Helper()
	resp, err := http.Get(base + "/api/v1/commands?cwd=" + dir)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var list struct {
		Items []struct {
			Name   string `json:"name"`
			Source string `json:"source"`
		} `json:"items"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&list); err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	for _, it := range list.Items {
		out[it.Name] = it.Source
	}
	return out
}
