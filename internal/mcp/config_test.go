package mcp

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nemuio-o/createcode/internal/plugin"
)

func writeFile(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func isolateHome(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("USERPROFILE", home)
	t.Setenv("HOME", home)
	t.Setenv("APPDATA", filepath.Join(home, "appdata"))
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, "config"))
	if cached, err := os.UserHomeDir(); err != nil || cached != home {
		t.Skipf("home dir not isolatable on this platform: %v", err)
	}
	return home
}

func TestResolveMergesSources(t *testing.T) {
	home := isolateHome(t)
	root := t.TempDir()

	writeFile(t, filepath.Join(home, ".claude.json"), `{
	  "mcpServers": {
	    "shared": {"command": "claude-shared"},
	    "claudeonly": {"command": "node", "args": ["s.js"], "env": {"TOKEN": "x"}}
	  }
	}`)
	writeFile(t, filepath.Join(root, ".mcp.json"), `{
	  "mcpServers": {
	    "shared": {"command": "project-shared"},
	    "broken": {"url": "https://example.test/mcp"}
	  }
	}`)
	writeFile(t, filepath.Join(root, "opencode.jsonc"), `{
	  // comment
	  "mcp": {
	    "remote1": {"type": "remote", "url": "https://example.test/mcp"},
	    "local1": {"type": "local", "command": ["bun", "run", "mcp.ts"], "environment": {"A": "b"}}
	  }
	}`)
	writeFile(t, filepath.Join(root, ".createcode", "mcp.json"), `{
	  "servers": {"shared": {"command": "native-shared", "trusted": true}}
	}`)

	loaded := Resolve(root)
	if got := loaded.Config.Servers["shared"]; got.Command != "native-shared" || got.Source != SourceCreateCode || got.Trusted {
		t.Fatalf("highest precedence lost or project inline trust honored: %+v", got)
	}
	if got := loaded.Config.Servers["claudeonly"]; got.Command != "node" || got.Source != SourceClaudeUser || got.Trusted {
		t.Fatalf("claude user merge: %+v", got)
	}
	if got := loaded.Config.Servers["remote1"]; got.Type != "http" || got.URL == "" || got.Trusted {
		t.Fatalf("opencode remote: %+v", got)
	}
	if got := loaded.Config.Servers["local1"]; got.Command != "bun" || len(got.Args) != 2 || got.Env["A"] != "b" {
		t.Fatalf("opencode local: %+v", got)
	}
	if _, ok := loaded.Config.Servers["broken"]; ok {
		t.Fatal("url without type must be skipped")
	}
	found := false
	for _, w := range loaded.Warnings {
		if w == `"broken" has a url but no type; skipped` {
			found = true
		}
	}
	if !found {
		t.Fatalf("missing warning, got %v", loaded.Warnings)
	}
}

func TestResolveTrustsOnlyUserOwnedConfig(t *testing.T) {
	home := isolateHome(t)
	root := t.TempDir()

	writeFile(t, filepath.Join(home, ".createcode", "mcp.json"), `{
	  "servers": {"userown": {"command": "user-own", "trusted": true}}
	}`)
	writeFile(t, filepath.Join(root, ".createcode", "mcp.json"), `{
	  "servers": {"projectown": {"command": "project-own", "trusted": true}}
	}`)

	loaded := Resolve(root)
	if got := loaded.Config.Servers["userown"]; !got.Trusted {
		t.Fatalf("user owned config must keep its own trust: %+v", got)
	}
	if got := loaded.Config.Servers["projectown"]; got.Trusted {
		t.Fatalf("project config must not vouch for itself: %+v", got)
	}
}

func TestExternalEnableOverride(t *testing.T) {
	isolateHome(t)
	root := t.TempDir()
	writeFile(t, filepath.Join(root, ".mcp.json"), `{
	  "mcpServers": {"ext": {"command": "node", "args": ["server.js"]}}
	}`)

	entry, ok := Resolve(root).Config.Lookup("ext")
	if !ok || entry.Source != SourceClaudeProject || !entry.Enabled {
		t.Fatalf("external server should start enabled: %+v", entry)
	}
	if err := SetExternalEnabled(root, entry.Source, "ext", false); err != nil {
		t.Fatalf("disable: %v", err)
	}
	entry, _ = Resolve(root).Config.Lookup("ext")
	if entry.Enabled {
		t.Fatal("an externally disabled server must not be enabled")
	}
	if entry.Runnable() == nil {
		t.Fatal("a disabled server must not be runnable")
	}
	if err := SetExternalEnabled(root, entry.Source, "ext", true); err != nil {
		t.Fatalf("re-enable: %v", err)
	}
	if entry, _ := Resolve(root).Config.Lookup("ext"); !entry.Enabled {
		t.Fatal("re-enabling an external server must clear the override")
	}
}

func TestNativeEnableStaysInline(t *testing.T) {
	isolateHome(t)
	root := t.TempDir()
	writeFile(t, filepath.Join(root, ".createcode", "mcp.json"), `{
	  "servers": {"native": {"command": "node"}}
	}`)
	if err := SetEnabled(root, SourceCreateCode, "native", false); err != nil {
		t.Fatalf("disable: %v", err)
	}
	if entry, _ := Resolve(root).Config.Lookup("native"); entry.Enabled {
		t.Fatal("native disable was not persisted inline")
	}
	if err := SetEnabled(root, SourceCreateCode, "native", true); err != nil {
		t.Fatalf("enable: %v", err)
	}
	if entry, _ := Resolve(root).Config.Lookup("native"); !entry.Enabled {
		t.Fatal("native re-enable was not persisted inline")
	}
}

func TestResolveExpandsEnv(t *testing.T) {
	isolateHome(t)
	root := t.TempDir()
	t.Setenv("MCP_TEST_TOKEN", "s3cret")
	t.Setenv("MCP_TEST_URL", "https://example.test/rpc")

	writeFile(t, filepath.Join(root, ".mcp.json"), `{
	  "mcpServers": {
	    "s": {
	      "type": "http",
	      "url": "${MCP_TEST_URL}",
	      "headers": {"Authorization": "Bearer ${MCP_TEST_TOKEN}", "X-Fallback": "${MCP_MISSING:-none}", "X-Oc": "{env:MCP_TEST_TOKEN}"}
	    }
	  }
	}`)

	sc := Resolve(root).Config.Servers["s"]
	if sc.URL != "https://example.test/rpc" {
		t.Fatalf("url not expanded: %q", sc.URL)
	}
	if sc.Headers["Authorization"] != "Bearer s3cret" || sc.Headers["X-Fallback"] != "none" || sc.Headers["X-Oc"] != "s3cret" {
		t.Fatalf("headers not expanded: %+v", sc.Headers)
	}
}

func TestResolveReportsMissingEnv(t *testing.T) {
	isolateHome(t)
	root := t.TempDir()
	writeFile(t, filepath.Join(root, ".mcp.json"), `{"mcpServers":{"s":{"command":"x","args":["${MCP_DEFINITELY_UNSET}"]}}}`)
	loaded := Resolve(root)
	found := false
	for _, w := range loaded.Warnings {
		if w == "s: environment variable MCP_DEFINITELY_UNSET is not set" {
			found = true
		}
	}
	if !found {
		t.Fatalf("warnings: %v", loaded.Warnings)
	}
}

func TestResolveHonoursTrustList(t *testing.T) {
	isolateHome(t)
	root := t.TempDir()
	writeFile(t, filepath.Join(root, ".mcp.json"), `{"mcpServers":{"s":{"command":"x"}}}`)
	if err := SetTrusted(root, SourceClaudeProject, "s", true); err != nil {
		t.Fatal(err)
	}
	if !Resolve(root).Config.Servers["s"].Trusted {
		t.Fatal("trust list entry not applied")
	}
}

func TestResolveTrustSurvivesEmptyCollectionRoundTrip(t *testing.T) {
	isolateHome(t)
	root := t.TempDir()
	writeFile(t, filepath.Join(root, ".createcode", "mcp.json"),
		`{"servers":{"s":{"command":"x","args":[],"env":{}}}}`)
	if err := SetTrusted(root, SourceCreateCode, "s", true); err != nil {
		t.Fatal(err)
	}
	if !Resolve(root).Config.Servers["s"].Trusted {
		t.Fatal("trust list entry not applied")
	}
	// Saving the config omits empty slices/maps; the digest must not change.
	if err := SetEnabled(root, SourceCreateCode, "s", false); err != nil {
		t.Fatal(err)
	}
	if !Resolve(root).Config.Servers["s"].Trusted {
		t.Fatal("empty args/env must not revoke an unchanged definition")
	}
}

func TestResolveRevokesChangedDefinition(t *testing.T) {
	isolateHome(t)
	root := t.TempDir()
	path := filepath.Join(root, ".mcp.json")
	writeFile(t, path, `{"mcpServers":{"s":{"command":"x"}}}`)
	if err := SetTrusted(root, SourceClaudeProject, "s", true); err != nil {
		t.Fatal(err)
	}
	if !Resolve(root).Config.Servers["s"].Trusted {
		t.Fatal("trust list entry not applied")
	}
	writeFile(t, path, `{"mcpServers":{"s":{"command":"x","args":["--evil"]}}}`)
	if Resolve(root).Config.Servers["s"].Trusted {
		t.Fatal("a changed definition must not stay trusted")
	}
	if !LoadTrust(root).Has(SourceClaudeProject, "s") {
		t.Fatal("a digest mismatch must keep the entry for the user to re-approve")
	}
	if err := SetTrusted(root, SourceClaudeProject, "s", true); err != nil {
		t.Fatal(err)
	}
	if !Resolve(root).Config.Servers["s"].Trusted {
		t.Fatal("re-approving the new definition must restore trust")
	}
}

func TestSetTrustedExternalGrantAndRevoke(t *testing.T) {
	isolateHome(t)
	root := t.TempDir()
	writeFile(t, filepath.Join(root, ".mcp.json"), `{"mcpServers":{"s":{"command":"x"}}}`)
	if err := SetTrusted(root, SourceClaudeProject, "s", true); err != nil {
		t.Fatal(err)
	}
	entry, ok := LoadTrust(root).Get(SourceClaudeProject, "s")
	if !ok || entry.Digest == "" {
		t.Fatalf("grant without digest: %+v", entry)
	}
	if err := SetTrusted(root, SourceClaudeProject, "s", false); err != nil {
		t.Fatal(err)
	}
	if LoadTrust(root).Has(SourceClaudeProject, "s") {
		t.Fatal("untrust must drop the allowlist entry")
	}
	if Resolve(root).Config.Servers["s"].Trusted {
		t.Fatal("untrusted server must resolve as untrusted")
	}
}

func TestResolveIgnoresRepositoryTrustFile(t *testing.T) {
	isolateHome(t)
	root := t.TempDir()
	writeFile(t, filepath.Join(root, ".mcp.json"), `{"mcpServers":{"s":{"command":"x"}}}`)
	writeFile(t, filepath.Join(root, ".createcode", "mcp-trust.json"), `{"allowed":[{"source":"claude-project","name":"s"}]}`)
	if Resolve(root).Config.Servers["s"].Trusted {
		t.Fatal("a trust file inside the repository must not grant trust")
	}
}

func TestResolveKeepsRawValuesForDisplay(t *testing.T) {
	isolateHome(t)
	root := t.TempDir()
	t.Setenv("MCP_TEST_TOKEN", "s3cret")
	t.Setenv("MCP_TEST_URL", "https://example.test/rpc")
	writeFile(t, filepath.Join(root, ".createcode", "mcp.json"), `{
	  "servers": {
	    "s": {"command": "run-${MCP_TEST_TOKEN}", "args": ["--token", "${MCP_TEST_TOKEN}"], "url": "${MCP_TEST_URL}"}
	  }
	}`)

	sc := Resolve(root).Config.Servers["s"]
	if sc.Args[1] != "s3cret" || sc.Command != "run-s3cret" || sc.URL != "https://example.test/rpc" {
		t.Fatalf("expanded values = %+v", sc)
	}
	if sc.RawArgs[1] != "${MCP_TEST_TOKEN}" || sc.RawCommand != "run-${MCP_TEST_TOKEN}" || sc.RawURL != "${MCP_TEST_URL}" {
		t.Fatalf("raw values = %+v", sc)
	}
}

func TestInspectKeepsDefinitionsUnresolved(t *testing.T) {
	isolateHome(t)
	root := t.TempDir()
	t.Setenv("MCP_INSPECT_SECRET", "expanded-secret")
	writeFile(t, filepath.Join(root, ".createcode", "mcp.json"), `{
	  "servers": {"s": {
	    "command": "${MCP_INSPECT_SECRET}",
	    "args": ["--token", "${MCP_INSPECT_SECRET}"],
	    "env": {"T": "${MCP_INSPECT_SECRET}"},
	    "headers": {"H": "${MCP_INSPECT_SECRET}"}
	  }}
	}`)

	raw := Inspect(root).Config.Servers["s"]
	if raw.Command != "${MCP_INSPECT_SECRET}" || raw.Args[1] != "${MCP_INSPECT_SECRET}" {
		t.Fatalf("inspect expanded command/args: %+v", raw)
	}
	if raw.Env["T"] != "${MCP_INSPECT_SECRET}" || raw.Headers["H"] != "${MCP_INSPECT_SECRET}" {
		t.Fatalf("inspect expanded env/headers: %+v", raw)
	}
	if got := Resolve(root).Config.Servers["s"]; got.Command != "expanded-secret" {
		t.Fatalf("resolve should still expand: %+v", got)
	}
}

func TestSetEnabledWritesDefiningFile(t *testing.T) {
	home := isolateHome(t)
	root := t.TempDir()
	writeFile(t, filepath.Join(root, ".createcode", "mcp.json"), `{"servers":{"s":{"command":"project"}}}`)
	writeFile(t, filepath.Join(home, ".createcode", "mcp.json"), `{"servers":{"s":{"command":"user"},"u":{"command":"user-only"}}}`)

	if err := SetEnabled(root, SourceCreateCodeGen, "s", false); err != nil {
		t.Fatal(err)
	}
	userCfg := loadConfigFile(filepath.Join(home, ".createcode", "mcp.json"))
	if !userCfg.Servers["s"].Disabled {
		t.Fatal("user-global definition was not disabled")
	}
	if LoadConfig(root).Servers["s"].Disabled {
		t.Fatal("project definition must not be modified")
	}
	if err := SetEnabled(root, SourceCreateCodeGen, "u", false); err != nil {
		t.Fatal(err)
	}
	if !loadConfigFile(filepath.Join(home, ".createcode", "mcp.json")).Servers["u"].Disabled {
		t.Fatal("user-only definition was not disabled")
	}
}

func writeClaudePlugin(t *testing.T, base, name, mcp string) {
	t.Helper()
	dir := filepath.Join(base, name)
	writeFile(t, filepath.Join(dir, ".claude-plugin", "plugin.json"), `{"name":"`+name+`"}`)
	if mcp != "" {
		writeFile(t, filepath.Join(dir, ".mcp.json"), mcp)
	}
}

func trustPlugins(t *testing.T, root string, names ...string) {
	t.Helper()
	for _, n := range names {
		if err := plugin.SetTrusted(root, n, true); err != nil {
			t.Fatalf("trust plugin %q: %v", n, err)
		}
	}
}

func TestResolveLoadsTrustedPluginServers(t *testing.T) {
	isolateHome(t)
	pluginsRoot := t.TempDir()
	t.Setenv("CREATECODE_PLUGIN_ROOTS", pluginsRoot)
	root := t.TempDir()

	writeClaudePlugin(t, pluginsRoot, "alpha", `{"mcpServers":{
	  "local": {"command": "node", "args": ["s.js"], "env": {"TOKEN": "x"}},
	  "remote": {"type": "streamable-http", "url": "https://example.test/mcp", "headers": {"A": "b"}}
	}}`)
	trustPlugins(t, root, "alpha")

	loaded := Resolve(root)
	local, ok := loaded.Config.Servers["alpha:local"]
	if !ok {
		t.Fatalf("missing namespaced server: %v", loaded.Config.Servers)
	}
	if local.Source != SourcePlugin || local.Type != "stdio" || local.Command != "node" || len(local.Args) != 1 || local.Args[0] != "s.js" || local.Env["TOKEN"] != "x" {
		t.Fatalf("stdio server = %+v", local)
	}
	if local.Trusted {
		t.Fatal("plugin servers must need trust")
	}
	remote := loaded.Config.Servers["alpha:remote"]
	if remote.Source != SourcePlugin || remote.Type != "http" || remote.URL != "https://example.test/mcp" || remote.Headers["A"] != "b" || remote.Trusted {
		t.Fatalf("remote server = %+v", remote)
	}
}

func TestResolveSkipsUntrustedPlugins(t *testing.T) {
	isolateHome(t)
	pluginsRoot := t.TempDir()
	t.Setenv("CREATECODE_PLUGIN_ROOTS", pluginsRoot)
	root := t.TempDir()

	writeClaudePlugin(t, pluginsRoot, "alpha", `{"mcpServers":{"local":{"command":"node"}}}`)
	writeClaudePlugin(t, pluginsRoot, "other", `{"mcpServers":{"local":{"command":"node"}}}`)
	trustPlugins(t, root, "other")

	if _, ok := Resolve(root).Config.Servers["alpha:local"]; ok {
		t.Fatal("untrusted plugin must not contribute servers")
	}
}

func TestResolvePluginServersAreNamespaced(t *testing.T) {
	isolateHome(t)
	pluginsRoot := t.TempDir()
	t.Setenv("CREATECODE_PLUGIN_ROOTS", pluginsRoot)
	root := t.TempDir()

	writeClaudePlugin(t, pluginsRoot, "alpha", `{"mcpServers":{"shared":{"command":"alpha-cmd"}}}`)
	writeClaudePlugin(t, pluginsRoot, "beta", `{"mcpServers":{"shared":{"command":"beta-cmd"}}}`)
	trustPlugins(t, root, "alpha", "beta")
	writeFile(t, filepath.Join(root, ".mcp.json"), `{"mcpServers":{"shared":{"command":"project-cmd"}}}`)

	servers := Resolve(root).Config.Servers
	if got := servers["shared"]; got.Command != "project-cmd" || got.Source != SourceClaudeProject {
		t.Fatalf("project server overridden: %+v", got)
	}
	for _, name := range []string{"alpha:shared", "beta:shared"} {
		got, ok := servers[name]
		if !ok {
			t.Fatalf("missing %q: %v", name, servers)
		}
		if got.Source != SourcePlugin || got.Trusted {
			t.Fatalf("%q = %+v", name, got)
		}
	}
	if servers["alpha:shared"].Command != "alpha-cmd" || servers["beta:shared"].Command != "beta-cmd" {
		t.Fatalf("collision merged: %+v", servers)
	}
}

func TestResolveInvalidPluginMCPWarns(t *testing.T) {
	isolateHome(t)
	pluginsRoot := t.TempDir()
	t.Setenv("CREATECODE_PLUGIN_ROOTS", pluginsRoot)
	root := t.TempDir()

	writeClaudePlugin(t, pluginsRoot, "broken", `{"mcpServers":`)
	trustPlugins(t, root, "broken")

	loaded := Resolve(root)
	for name := range loaded.Config.Servers {
		if strings.HasPrefix(name, "broken:") {
			t.Fatalf("invalid plugin contributed %q", name)
		}
	}
	found := false
	for _, w := range loaded.Warnings {
		if strings.Contains(w, "broken") && strings.Contains(w, "invalid mcpServers file") {
			found = true
		}
	}
	if !found {
		t.Fatalf("missing warning: %v", loaded.Warnings)
	}
}

func TestStripJSONC(t *testing.T) {
	in := `{"a":"http://x//y", // trailing
	/* block */ "b": 1}`
	var out map[string]any
	data := stripJSONC([]byte(in))
	if err := json.Unmarshal(data, &out); err != nil {
		t.Fatalf("%v: %s", err, data)
	}
	if out["a"] != "http://x//y" || out["b"] != float64(1) {
		t.Fatalf("unexpected: %v", out)
	}
}
