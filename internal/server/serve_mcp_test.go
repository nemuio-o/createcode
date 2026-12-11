package server

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/nemuio-o/createcode/internal/mcp"
)

func putMCP(t *testing.T, base, dir string, body map[string]any) (*http.Response, map[string]any) {
	t.Helper()
	raw, _ := json.Marshal(body)
	req, _ := http.NewRequest(http.MethodPut, base+"/api/v1/mcp?cwd="+dir, bytes.NewReader(raw))
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	var out map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&out)
	resp.Body.Close()
	return resp, out
}

func TestMCPTrustEndpoint(t *testing.T) {
	isolateHomeDir(t)
	s := newTestServer(t, 2, time.Second)
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, ".mcp.json"), []byte(`{"mcpServers":{"ext":{"command":"node","args":["s.js"],"env":{"TOKEN":"secret-value"}}}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(s.handler())
	defer ts.Close()

	resp, err := http.Get(ts.URL + "/api/v1/mcp?cwd=" + dir)
	if err != nil {
		t.Fatal(err)
	}
	var list struct {
		Servers map[string]struct {
			Source    string `json:"source"`
			Transport string `json:"transport"`
			Trusted   bool   `json:"trusted"`
		} `json:"servers"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&list); err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	ext, ok := list.Servers["ext"]
	if !ok {
		t.Fatalf("ext missing: %+v", list)
	}
	if ext.Source != "claude-project" || ext.Transport != "stdio" || ext.Trusted {
		t.Fatalf("view = %+v", ext)
	}

	resp, updated := putMCP(t, ts.URL, dir, map[string]any{"name": "ext", "source": "claude-project", "trusted": true})
	if resp.StatusCode != http.StatusOK || updated["trusted"] != true {
		t.Fatalf("trust update: status=%d body=%+v", resp.StatusCode, updated)
	}
	if !mcp.LoadTrust(dir).Has("claude-project", "ext") {
		t.Fatal("trust entry not persisted")
	}
	if _, err := os.Stat(filepath.Join(dir, ".createcode", "mcp-trust.json")); !os.IsNotExist(err) {
		t.Fatal("trust file must not be written inside the repository")
	}

	resp, updated = putMCP(t, ts.URL, dir, map[string]any{"name": "ext", "enabled": false})
	if resp.StatusCode != http.StatusOK || updated["enabled"] != false {
		t.Fatalf("external disable: status=%d body=%+v", resp.StatusCode, updated)
	}
	if entry, _ := mcp.Resolve(dir).Config.Lookup("ext"); entry.Enabled {
		t.Fatal("an external server must be disabled by the user-owned override")
	}
}

func TestMCPListKeepsRawValues(t *testing.T) {
	isolateHomeDir(t)
	s := newTestServer(t, 2, time.Second)
	dir := t.TempDir()
	t.Setenv("MCP_TEST_SECRET", "expanded-secret")
	writeServeFile(t, filepath.Join(dir, ".createcode", "mcp.json"), `{
	  "servers": {"s": {"command": "run-${MCP_TEST_SECRET}", "args": ["--token", "${MCP_TEST_SECRET}"]}}
	}`)
	ts := httptest.NewServer(s.handler())
	defer ts.Close()

	resp, err := http.Get(ts.URL + "/api/v1/mcp?cwd=" + dir)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var list struct {
		Servers map[string]struct {
			Command string   `json:"command"`
			Args    []string `json:"args"`
		} `json:"servers"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&list); err != nil {
		t.Fatal(err)
	}
	srv := list.Servers["s"]
	if srv.Command != "run-${MCP_TEST_SECRET}" {
		t.Fatalf("command leaked the expanded value: %q", srv.Command)
	}
	if len(srv.Args) != 2 || srv.Args[1] != "${MCP_TEST_SECRET}" {
		t.Fatalf("args leaked the expanded value: %+v", srv.Args)
	}
}

func TestMCPUpdateWritesUserGlobalConfig(t *testing.T) {
	home := isolateHomeDir(t)
	s := newTestServer(t, 2, time.Second)
	dir := t.TempDir()
	globalPath := filepath.Join(home, ".createcode", "mcp.json")
	writeServeFile(t, globalPath, `{"servers":{"gen":{"command":"node"}}}`)
	ts := httptest.NewServer(s.handler())
	defer ts.Close()

	resp, err := http.Get(ts.URL + "/api/v1/mcp?cwd=" + dir)
	if err != nil {
		t.Fatal(err)
	}
	var list struct {
		Servers map[string]struct {
			Source string `json:"source"`
		} `json:"servers"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&list); err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if got := list.Servers["gen"].Source; got != "createcode-user" {
		t.Fatalf("source = %q, want createcode-user", got)
	}

	resp, _ = putMCP(t, ts.URL, dir, map[string]any{"name": "gen", "source": "createcode-user", "enabled": false})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("disable user-global = %d, want 200", resp.StatusCode)
	}
	var global struct {
		Servers map[string]struct {
			Disabled bool `json:"disabled"`
		} `json:"servers"`
	}
	data, err := os.ReadFile(globalPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, &global); err != nil {
		t.Fatal(err)
	}
	if !global.Servers["gen"].Disabled {
		t.Fatalf("user-global definition not disabled: %s", data)
	}
	if _, err := os.Stat(filepath.Join(dir, ".createcode", "mcp.json")); !os.IsNotExist(err) {
		t.Fatal("updating a user-global server must not create a project config")
	}
}

func TestMCPUntrustClearsUserGlobalInlineTrust(t *testing.T) {
	home := isolateHomeDir(t)
	s := newTestServer(t, 2, time.Second)
	dir := t.TempDir()
	globalPath := filepath.Join(home, ".createcode", "mcp.json")
	writeServeFile(t, globalPath, `{"servers":{"gen":{"command":"node","trusted":true}}}`)
	list := mcp.LoadTrust(dir)
	if err := list.Set(dir, "createcode-user", "gen", true, "seed-digest"); err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(s.handler())
	defer ts.Close()

	if !mcp.Resolve(dir).Config.Servers["gen"].Trusted {
		t.Fatal("user-global inline trust must be honoured")
	}
	resp, updated := putMCP(t, ts.URL, dir, map[string]any{"name": "gen", "source": "createcode-user", "trusted": false})
	if resp.StatusCode != http.StatusOK || updated["trusted"] != false {
		t.Fatalf("untrust update: status=%d body=%+v", resp.StatusCode, updated)
	}
	if mcp.Resolve(dir).Config.Servers["gen"].Trusted {
		t.Fatal("untrust must clear the inline flag")
	}
	if mcp.LoadTrust(dir).Has("createcode-user", "gen") {
		t.Fatal("untrust must drop the allowlist entry too")
	}
	var global struct {
		Servers map[string]struct {
			Trusted bool `json:"trusted"`
		} `json:"servers"`
	}
	data, err := os.ReadFile(globalPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, &global); err != nil {
		t.Fatal(err)
	}
	if global.Servers["gen"].Trusted {
		t.Fatalf("inline trust not cleared: %s", data)
	}
}

func TestMCPTrustWithoutDigestStaysCompatible(t *testing.T) {
	isolateHomeDir(t)
	s := newTestServer(t, 2, time.Second)
	dir := t.TempDir()
	writeServeFile(t, filepath.Join(dir, ".createcode", "mcp.json"),
		`{"servers":{"s":{"command":"node","args":["server.js"]}}}`)
	ts := httptest.NewServer(s.handler())
	defer ts.Close()

	resp, updated := putMCP(t, ts.URL, dir, map[string]any{
		"name": "s", "source": "createcode", "trusted": true,
	})
	if resp.StatusCode != http.StatusOK || updated["trusted"] != true {
		t.Fatalf("digest-less trust: status=%d body=%+v", resp.StatusCode, updated)
	}
	if !mcp.Resolve(dir).Config.Servers["s"].Trusted {
		t.Fatal("digest-less trust must still be recorded")
	}
}

func TestMCPTrustRejectsDigestMismatch(t *testing.T) {
	isolateHomeDir(t)
	s := newTestServer(t, 2, time.Second)
	dir := t.TempDir()
	writeServeFile(t, filepath.Join(dir, ".createcode", "mcp.json"),
		`{"servers":{"s":{"command":"node","args":["server.js"],"disabled":true}}}`)
	ts := httptest.NewServer(s.handler())
	defer ts.Close()

	resp, err := http.Get(ts.URL + "/api/v1/mcp?cwd=" + dir)
	if err != nil {
		t.Fatal(err)
	}
	var list struct {
		Servers map[string]struct {
			Digest  string `json:"digest"`
			Trusted bool   `json:"trusted"`
		} `json:"servers"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&list); err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	good := list.Servers["s"].Digest
	if good == "" {
		t.Fatal("server view must expose the definition digest")
	}

	resp, _ = putMCP(t, ts.URL, dir, map[string]any{
		"name": "s", "source": "createcode", "trusted": true, "digest": "stale-digest", "enabled": true,
	})
	if resp.StatusCode != http.StatusConflict {
		t.Fatalf("stale digest = %d, want 409", resp.StatusCode)
	}
	if got := mcp.LoadConfig(dir).Servers["s"]; !got.Disabled {
		t.Fatal("a rejected digest must not rewrite enabled")
	}
	if mcp.LoadTrust(dir).Has("createcode", "s") {
		t.Fatal("a rejected digest must not record trust")
	}
	if mcp.Resolve(dir).Config.Servers["s"].Trusted {
		t.Fatal("a rejected digest must leave the server untrusted")
	}

	resp, updated := putMCP(t, ts.URL, dir, map[string]any{
		"name": "s", "source": "createcode", "trusted": true, "digest": good,
	})
	if resp.StatusCode != http.StatusOK || updated["trusted"] != true {
		t.Fatalf("matching digest: status=%d body=%+v", resp.StatusCode, updated)
	}
	if !mcp.Resolve(dir).Config.Servers["s"].Trusted {
		t.Fatal("a matching digest must grant trust")
	}
}

func TestMCPEnabledNotPersistedWhenTrustWriteFails(t *testing.T) {
	isolateHomeDir(t)
	s := newTestServer(t, 2, time.Second)
	dir := t.TempDir()
	const original = `{"servers":{"s":{"command":"node","args":["server.js"],"disabled":true}}}`
	writeServeFile(t, filepath.Join(dir, ".createcode", "mcp.json"), original)
	ts := httptest.NewServer(s.handler())
	defer ts.Close()

	resp, err := http.Get(ts.URL + "/api/v1/mcp?cwd=" + dir)
	if err != nil {
		t.Fatal(err)
	}
	var list struct {
		Servers map[string]struct {
			Digest string `json:"digest"`
		} `json:"servers"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&list); err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	good := list.Servers["s"].Digest
	if good == "" {
		t.Fatal("server view must expose the definition digest")
	}

	if err := mcp.SaveTrust(dir, mcp.TrustList{}); err != nil {
		t.Fatal(err)
	}
	cfg, err := os.UserConfigDir()
	if err != nil {
		t.Fatal(err)
	}
	paths, err := filepath.Glob(filepath.Join(cfg, "createcode", "trust", "*", "mcp-trust.json"))
	if err != nil {
		t.Fatal(err)
	}
	if len(paths) != 1 {
		t.Fatalf("trust file paths = %v", paths)
	}

	// Control round: the same request succeeds while the trust file is
	// readable, so the 500 below is attributable to the corrupt file and not
	// to an unrelated failure such as a config lock timeout.
	body := map[string]any{
		"name": "s", "source": "createcode", "trusted": true, "digest": good, "enabled": true,
	}
	resp, _ = putMCP(t, ts.URL, dir, body)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("readable trust file = %d, want 200", resp.StatusCode)
	}
	if got := mcp.LoadConfig(dir).Servers["s"]; got.Disabled {
		t.Fatal("a successful trust write must enable the server")
	}

	writeServeFile(t, filepath.Join(dir, ".createcode", "mcp.json"), original)
	if err := os.WriteFile(paths[0], []byte(`{"allowed": `), 0o600); err != nil {
		t.Fatal(err)
	}

	// With the old ordering (SetEnabled first) the enabled flag would already be
	// persisted when the trust write fails, so this guards the order.
	resp, problem := putMCP(t, ts.URL, dir, body)
	if resp.StatusCode != http.StatusInternalServerError {
		t.Fatalf("corrupt trust file = %d, want 500", resp.StatusCode)
	}
	if detail, _ := problem["detail"].(string); detail == "" {
		t.Fatalf("500 body must carry a detail: %+v", problem)
	}
	if got, ok := mcp.LoadConfig(dir).Servers["s"]; !ok || !got.Disabled {
		t.Fatalf("a failed trust write must not enable the server: %+v", got)
	}
	raw, err := os.ReadFile(paths[0])
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(raw, []byte(`"s"`)) {
		t.Fatalf("a failed trust write must not record trust: %s", raw)
	}
}

func TestMCPExternalEnabledOverride(t *testing.T) {
	isolateHomeDir(t)
	s := newTestServer(t, 2, time.Second)
	dir := t.TempDir()
	path := filepath.Join(dir, ".mcp.json")
	writeServeFile(t, path, `{"mcpServers":{"ext":{"command":"node","args":["s.js"]}}}`)
	ts := httptest.NewServer(s.handler())
	defer ts.Close()

	before, ok := mcp.Resolve(dir).Config.Lookup("ext")
	if !ok || !before.Enabled {
		t.Fatalf("the project .mcp.json server must resolve enabled: %+v", before)
	}

	resp, problem := putMCP(t, ts.URL, dir, map[string]any{
		"name": "ext", "source": "claude-project", "enabled": false,
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("enabled on a non-native server = %d, want 200: %+v", resp.StatusCode, problem)
	}
	if enabled, _ := problem["enabled"].(bool); enabled {
		t.Fatalf("response enabled = %+v, want false", problem)
	}
	entry, _ := mcp.Resolve(dir).Config.Lookup("ext")
	if entry.Enabled || entry.Config.Command != "node" {
		t.Fatalf("override must disable without touching the definition: %+v", entry)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "disabled") {
		t.Fatalf("the enable override must not rewrite the external definition: %s", raw)
	}
	if mcp.LoadTrust(dir).Has("claude-project", "ext") {
		t.Fatal("disabling must not record trust")
	}

	resp, problem = putMCP(t, ts.URL, dir, map[string]any{
		"name": "ext", "source": "claude-project", "enabled": true,
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("re-enable = %d, want 200: %+v", resp.StatusCode, problem)
	}
	if entry, _ := mcp.Resolve(dir).Config.Lookup("ext"); !entry.Enabled {
		t.Fatal("re-enabling must clear the override")
	}

	// Trust and the enable override are separate writes, so a combined request
	// is refused before either is applied.
	resp, _ = putMCP(t, ts.URL, dir, map[string]any{
		"name": "ext", "source": "claude-project", "enabled": false, "trusted": true,
	})
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("combined trusted+enabled = %d, want 400", resp.StatusCode)
	}
	if entry, _ := mcp.Resolve(dir).Config.Lookup("ext"); !entry.Enabled || entry.Trusted {
		t.Fatalf("a refused combined request must change nothing: %+v", entry)
	}
}

func TestMCPUpdateRejectsSourceMismatch(t *testing.T) {
	home := isolateHomeDir(t)
	s := newTestServer(t, 2, time.Second)
	dir := t.TempDir()
	writeServeFile(t, filepath.Join(home, ".createcode", "mcp.json"), `{"servers":{"same":{"command":"user"}}}`)
	writeServeFile(t, filepath.Join(dir, ".createcode", "mcp.json"), `{"servers":{"same":{"command":"project"}}}`)
	ts := httptest.NewServer(s.handler())
	defer ts.Close()

	resp, _ := putMCP(t, ts.URL, dir, map[string]any{"name": "same", "source": "createcode-user", "enabled": false})
	if resp.StatusCode != http.StatusConflict {
		t.Fatalf("shadowed update = %d, want 409", resp.StatusCode)
	}
	if got := mcp.LoadConfig(dir).Servers["same"]; got.Disabled || got.Command != "project" {
		t.Fatalf("project config changed: %+v", got)
	}
}
