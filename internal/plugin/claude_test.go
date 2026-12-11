package plugin

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

func writeClaudeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func isolateConfig(t *testing.T) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("APPDATA", filepath.Join(home, "appdata"))
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, "config"))
}

func TestDiscoverClaudeManifestAndComponents(t *testing.T) {
	project := t.TempDir()
	dir := filepath.Join(project, ".claude", "plugins", "alpha")
	writeClaudeFile(t, filepath.Join(dir, ".claude-plugin", "plugin.json"),
		`{"name":"alpha","description":"alpha plugin","version":"1.2.3"}`)
	writeClaudeFile(t, filepath.Join(dir, "commands", "one.md"), "one")
	writeClaudeFile(t, filepath.Join(dir, "commands", "nested", "two.md"), "two")
	writeClaudeFile(t, filepath.Join(dir, "skills", "first", "SKILL.md"), "first")
	writeClaudeFile(t, filepath.Join(dir, "skills", "second", "SKILL.md"), "second")
	writeClaudeFile(t, filepath.Join(dir, "agents", "agent.md"), "agent")
	writeClaudeFile(t, filepath.Join(dir, "hooks", "hooks.json"), "{}")
	writeClaudeFile(t, filepath.Join(dir, ".mcp.json"), "{}")

	plugins := DiscoverClaude(project)
	if len(plugins) != 1 {
		t.Fatalf("plugins = %+v", plugins)
	}
	p := plugins[0]
	if p.Name != "alpha" || p.Description != "alpha plugin" || p.Version != "1.2.3" {
		t.Fatalf("manifest = %+v", p)
	}
	if p.Commands != 2 || p.Skills != 2 || p.Agents != 1 {
		t.Fatalf("counts = %+v", p)
	}
	if len(p.Warnings) != 0 {
		t.Fatalf("warnings = %v", p.Warnings)
	}
	if p.Trusted {
		t.Fatal("plugins must be untrusted by default")
	}
	if p.ManifestPath != filepath.Join(dir, ".claude-plugin", "plugin.json") {
		t.Fatalf("manifest path = %s", p.ManifestPath)
	}
	if p.HooksPath != filepath.Join(dir, "hooks", "hooks.json") || p.MCPServersPath != filepath.Join(dir, ".mcp.json") {
		t.Fatalf("component paths = %+v", p)
	}
}

func TestDiscoverClaudeWithoutManifest(t *testing.T) {
	project := t.TempDir()
	dir := filepath.Join(project, ".claude", "plugins", "beta")
	writeClaudeFile(t, filepath.Join(dir, "commands", "x.md"), "x")
	nested := filepath.Join(project, ".claude", "plugins", "vendor", "gamma")
	writeClaudeFile(t, filepath.Join(nested, ".claude-plugin", "plugin.json"), `{"name":"gamma"}`)

	plugins := DiscoverClaude(project)
	if len(plugins) != 2 || plugins[0].Name != "beta" || plugins[1].Name != "gamma" {
		t.Fatalf("plugins = %+v", plugins)
	}
	if plugins[0].Commands != 1 {
		t.Fatalf("commands = %d", plugins[0].Commands)
	}
	if len(plugins[0].Warnings) == 0 {
		t.Fatal("missing manifest should warn")
	}
}

func TestDiscoverClaudeUnsupportedKeys(t *testing.T) {
	project := t.TempDir()
	dir := filepath.Join(project, ".claude", "plugins", "delta")
	writeClaudeFile(t, filepath.Join(dir, ".claude-plugin", "plugin.json"),
		`{"name":"delta","lspServers":{},"outputStyles":{},"experimental":{},"dependencies":[],"mcpServers":{"srv":{}}}`)

	plugins := DiscoverClaude(project)
	if len(plugins) != 1 {
		t.Fatalf("plugins = %+v", plugins)
	}
	joined := strings.Join(plugins[0].Warnings, "\n")
	for _, want := range []string{"lspServers", "outputStyles", "experimental", "dependencies", "mcpServers"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("warnings = %v, missing %s", plugins[0].Warnings, want)
		}
	}
	if plugins[0].MCPServersPath != filepath.Join(dir, ".mcp.json") {
		t.Fatalf("object form must be ignored: %s", plugins[0].MCPServersPath)
	}
}

func TestDiscoverClaudeNameCollision(t *testing.T) {
	project := t.TempDir()
	writeClaudeFile(t, filepath.Join(project, ".claude", "plugins", "one", ".claude-plugin", "plugin.json"), `{"name":"dup"}`)
	userRoot := t.TempDir()
	writeClaudeFile(t, filepath.Join(userRoot, "two", ".claude-plugin", "plugin.json"), `{"name":"dup"}`)

	plugins := DiscoverClaude(project, userRoot)
	if len(plugins) != 1 {
		t.Fatalf("plugins = %+v", plugins)
	}
	if !strings.HasPrefix(plugins[0].Dir, filepath.Join(project, ".claude", "plugins")) {
		t.Fatalf("project plugin should win: %s", plugins[0].Dir)
	}
	if len(plugins[0].Warnings) == 0 || !strings.Contains(strings.Join(plugins[0].Warnings, "\n"), "duplicate") {
		t.Fatalf("warnings = %v", plugins[0].Warnings)
	}
}

func TestSetTrustedRoundtrip(t *testing.T) {
	isolateConfig(t)
	project := t.TempDir()
	alphaDir := filepath.Join(project, ".claude", "plugins", "alpha")
	betaDir := filepath.Join(project, ".claude", "plugins", "beta")
	writeClaudeFile(t, filepath.Join(betaDir, ".claude-plugin", "plugin.json"), `{"name":"beta"}`)
	writeClaudeFile(t, filepath.Join(alphaDir, ".claude-plugin", "plugin.json"), `{"name":"alpha"}`)

	if plugins := DiscoverClaude(project); plugins[0].Trusted || plugins[1].Trusted {
		t.Fatal("plugins must start untrusted")
	}
	if err := SetTrusted(project, "beta", true); err != nil {
		t.Fatal(err)
	}
	if err := SetTrusted(project, "alpha", true); err != nil {
		t.Fatal(err)
	}
	path, err := trustPath(project)
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var doc trustDoc
	if err := json.Unmarshal(data, &doc); err != nil {
		t.Fatal(err)
	}
	if len(doc.Trusted) != 2 || doc.Trusted[0].Name != "alpha" || doc.Trusted[1].Name != "beta" {
		t.Fatalf("trust file = %s", data)
	}
	if doc.Trusted[0].Dir != alphaDir || doc.Trusted[1].Dir != betaDir {
		t.Fatalf("trust dirs = %+v", doc.Trusted)
	}
	plugins := DiscoverClaude(project)
	if !plugins[0].Trusted || !plugins[1].Trusted {
		t.Fatalf("plugins = %+v", plugins)
	}
	if err := SetTrusted(project, "beta", false); err != nil {
		t.Fatal(err)
	}
	if DiscoverClaude(project)[1].Trusted {
		t.Fatal("trust removal not persisted")
	}
}

func TestTrustRevokedWhenContentChanges(t *testing.T) {
	isolateConfig(t)
	project := t.TempDir()
	dir := filepath.Join(project, ".claude", "plugins", "alpha")
	writeClaudeFile(t, filepath.Join(dir, ".claude-plugin", "plugin.json"), `{"name":"alpha"}`)
	command := filepath.Join(dir, "commands", "one.md")
	writeClaudeFile(t, command, "one")

	if err := SetTrusted(project, "alpha", true); err != nil {
		t.Fatal(err)
	}
	if !DiscoverClaude(project)[0].Trusted {
		t.Fatal("trust was not applied")
	}

	writeClaudeFile(t, command, "changed")
	future := time.Now().Add(2 * time.Second)
	if err := os.Chtimes(command, future, future); err != nil {
		t.Fatal(err)
	}
	if DiscoverClaude(project)[0].Trusted {
		t.Fatal("a changed plugin must not stay trusted")
	}
	entries, err := loadTrustStrict(project)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 {
		t.Fatalf("the stale entry must remain for re-approval: %+v", entries)
	}
	if err := SetTrusted(project, "alpha", true); err != nil {
		t.Fatal(err)
	}
	if !DiscoverClaude(project)[0].Trusted {
		t.Fatal("re-approving the new content must restore trust")
	}
}

func TestDiscoverClaudeWarnsOnCorruptTrustFile(t *testing.T) {
	isolateConfig(t)
	project := t.TempDir()
	for _, name := range []string{"alpha", "beta"} {
		writeClaudeFile(t,
			filepath.Join(project, ".claude", "plugins", name, ".claude-plugin", "plugin.json"),
			`{"name":"`+name+`"}`)
	}
	path, err := trustPath(project)
	if err != nil {
		t.Fatal(err)
	}
	if err := SetTrusted(project, "alpha", true); err != nil {
		t.Fatal(err)
	}
	trusted := DiscoverClaude(project)
	if len(trusted) != 2 {
		t.Fatalf("plugins = %+v", trusted)
	}
	for _, p := range trusted {
		switch p.Name {
		case "alpha":
			if !p.Trusted {
				t.Fatal("alpha must be trusted after SetTrusted")
			}
		case "beta":
			if p.Trusted {
				t.Fatal("beta must stay untrusted")
			}
		default:
			t.Fatalf("unexpected plugin %q", p.Name)
		}
	}
	writeClaudeFile(t, path, `{"trusted":`)

	plugins := DiscoverClaude(project)
	if len(plugins) != 2 {
		t.Fatalf("plugins = %+v", plugins)
	}
	for _, p := range plugins {
		if p.Trusted {
			t.Fatalf("%s must be untrusted when the trust file is corrupt", p.Name)
		}
		if !strings.Contains(strings.Join(p.Warnings, "\n"), "all plugins are treated as untrusted") {
			t.Fatalf("%s warnings = %v, want the trust-file warning", p.Name, p.Warnings)
		}
	}
}

func TestTrustRevokedWhenHookScriptChanges(t *testing.T) {
	isolateConfig(t)
	project := t.TempDir()
	dir := filepath.Join(project, ".claude", "plugins", "alpha")
	writeClaudeFile(t, filepath.Join(dir, ".claude-plugin", "plugin.json"), `{"name":"alpha"}`)
	writeClaudeFile(t, filepath.Join(dir, "hooks", "hooks.json"), `{"hooks":{}}`)
	script := filepath.Join(dir, "scripts", "check.js")
	writeClaudeFile(t, script, "console.log('one')")

	if err := SetTrusted(project, "alpha", true); err != nil {
		t.Fatal(err)
	}
	if !DiscoverClaude(project)[0].Trusted {
		t.Fatal("trust was not applied")
	}

	writeClaudeFile(t, script, "console.log('changed')")
	future := time.Now().Add(2 * time.Second)
	if err := os.Chtimes(script, future, future); err != nil {
		t.Fatal(err)
	}
	if DiscoverClaude(project)[0].Trusted {
		t.Fatal("a changed hook script must revoke trust")
	}
}

func TestTrustRevokedWhenHiddenSkillChanges(t *testing.T) {
	isolateConfig(t)
	project := t.TempDir()
	dir := filepath.Join(project, ".claude", "plugins", "alpha")
	writeClaudeFile(t, filepath.Join(dir, ".claude-plugin", "plugin.json"), `{"name":"alpha"}`)
	skill := filepath.Join(dir, "skills", ".hidden", "SKILL.md")
	writeClaudeFile(t, skill, "one")

	if err := SetTrusted(project, "alpha", true); err != nil {
		t.Fatal(err)
	}
	if !DiscoverClaude(project)[0].Trusted {
		t.Fatal("trust was not applied")
	}

	writeClaudeFile(t, skill, "changed")
	future := time.Now().Add(2 * time.Second)
	if err := os.Chtimes(skill, future, future); err != nil {
		t.Fatal(err)
	}
	if DiscoverClaude(project)[0].Trusted {
		t.Fatal("a changed hidden skill must revoke trust")
	}
}

func TestSetTrustedRejectsCorruptTrustFile(t *testing.T) {
	isolateConfig(t)
	project := t.TempDir()
	dir := filepath.Join(project, ".claude", "plugins", "alpha")
	writeClaudeFile(t, filepath.Join(dir, ".claude-plugin", "plugin.json"), `{"name":"alpha"}`)
	path, err := trustPath(project)
	if err != nil {
		t.Fatal(err)
	}
	writeClaudeFile(t, path, "{not json")
	if err := SetTrusted(project, "alpha", true); err == nil {
		t.Fatal("a corrupt trust file must abort the write")
	}
	if err := SetTrusted(project, "alpha", false); err == nil {
		t.Fatal("a corrupt trust file must abort an untrust write too")
	}
	if DiscoverClaude(project)[0].Trusted {
		t.Fatal("a corrupt trust file must not grant trust")
	}
}

func TestTrustRevokedWhenSymlinkedCommandChanges(t *testing.T) {
	isolateConfig(t)
	project := t.TempDir()
	dir := filepath.Join(project, ".claude", "plugins", "alpha")
	writeClaudeFile(t, filepath.Join(dir, ".claude-plugin", "plugin.json"), `{"name":"alpha"}`)
	target := filepath.Join(project, "shared-command.md")
	writeClaudeFile(t, target, "one")
	command := filepath.Join(dir, "commands", "one.md")
	if err := os.MkdirAll(filepath.Dir(command), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, command); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}

	if err := SetTrusted(project, "alpha", true); err != nil {
		t.Fatal(err)
	}
	if !DiscoverClaude(project)[0].Trusted {
		t.Fatal("trust was not applied")
	}
	writeClaudeFile(t, target, "changed")
	future := time.Now().Add(2 * time.Second)
	if err := os.Chtimes(target, future, future); err != nil {
		t.Fatal(err)
	}
	if DiscoverClaude(project)[0].Trusted {
		t.Fatal("a changed symlink target must revoke trust")
	}
}

func TestTrustRequiresDigest(t *testing.T) {
	isolateConfig(t)
	project := t.TempDir()
	dir := filepath.Join(project, ".claude", "plugins", "alpha")
	writeClaudeFile(t, filepath.Join(dir, ".claude-plugin", "plugin.json"), `{"name":"alpha"}`)

	path, err := trustPath(project)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	data, _ := json.Marshal(trustDoc{Trusted: []trustEntry{{Dir: dir, Name: "alpha"}}})
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	if DiscoverClaude(project)[0].Trusted {
		t.Fatal("a legacy entry without a digest must not apply")
	}
}

func TestTrustFileInRepositoryIsIgnored(t *testing.T) {
	isolateConfig(t)
	project := t.TempDir()
	dir := filepath.Join(project, ".claude", "plugins", "beta")
	writeClaudeFile(t, filepath.Join(dir, ".claude-plugin", "plugin.json"), `{"name":"beta"}`)
	p := DiscoverClaude(project)[0]
	data, err := json.Marshal(trustDoc{Trusted: []trustEntry{{Dir: dir, Name: "beta", Digest: pluginDigest(p)}}})
	if err != nil {
		t.Fatal(err)
	}
	writeClaudeFile(t, filepath.Join(project, ".createcode", "plugin-trust.json"), string(data))
	if DiscoverClaude(project)[0].Trusted {
		t.Fatal("a trust file inside the repository must not be honoured")
	}
}

func TestTrustRequiresMatchingDirectory(t *testing.T) {
	isolateConfig(t)
	project := t.TempDir()
	pluginsRoot := t.TempDir()
	t.Setenv("CREATECODE_PLUGIN_ROOTS", pluginsRoot)
	dir := filepath.Join(pluginsRoot, "dup")
	writeClaudeFile(t, filepath.Join(dir, ".claude-plugin", "plugin.json"), `{"name":"dup"}`)

	path, err := trustPath(project)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	p := DiscoverClaude(project, pluginsRoot)[0]
	data, _ := json.Marshal(trustDoc{Trusted: []trustEntry{{
		Dir: t.TempDir(), Name: "dup", Digest: pluginDigest(p),
	}}})
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	if DiscoverClaude(project, pluginsRoot)[0].Trusted {
		t.Fatal("a trust entry with the same name but another directory must not apply")
	}

	if err := SetTrusted(project, "dup", true); err != nil {
		t.Fatal(err)
	}
	if !DiscoverClaude(project, pluginsRoot)[0].Trusted {
		t.Fatal("trust for the matching directory was not applied")
	}
}

func TestPluginCommandsFiltersUntrusted(t *testing.T) {
	isolateConfig(t)
	project := t.TempDir()
	dir := filepath.Join(project, ".claude", "plugins", "gamma")
	writeClaudeFile(t, filepath.Join(dir, ".claude-plugin", "plugin.json"), `{"name":"gamma"}`)
	writeClaudeFile(t, filepath.Join(dir, "commands", "one.md"), "one")

	if got := PluginCommands(project); len(got) != 0 {
		t.Fatalf("untrusted plugins must not contribute: %+v", got)
	}
	if err := SetTrusted(project, "gamma", true); err != nil {
		t.Fatal(err)
	}
	got := PluginCommands(project)
	if len(got) != 1 || got[0].Name != "gamma" || got[0].CommandsDir != filepath.Join(dir, "commands") {
		t.Fatalf("PluginCommands = %+v", got)
	}
	if err := SetTrusted(project, "gamma", false); err != nil {
		t.Fatal(err)
	}
	if got := PluginCommands(project); len(got) != 0 {
		t.Fatalf("untrusted plugins must not contribute: %+v", got)
	}
}

func TestPluginCommandsIncludeUserRoots(t *testing.T) {
	isolateConfig(t)
	project := t.TempDir()
	userRoot := t.TempDir()
	t.Setenv("CREATECODE_PLUGIN_ROOTS", userRoot)
	dir := filepath.Join(userRoot, "delta")
	writeClaudeFile(t, filepath.Join(dir, ".claude-plugin", "plugin.json"), `{"name":"delta"}`)
	writeClaudeFile(t, filepath.Join(dir, "commands", "one.md"), "one")
	if err := SetTrusted(project, "delta", true); err != nil {
		t.Fatal(err)
	}
	got := PluginCommands(project)
	if len(got) != 1 || got[0].Name != "delta" {
		t.Fatalf("user plugin commands missing: %+v", got)
	}
}

func linkDir(t *testing.T, target, link string) {
	t.Helper()
	if err := os.Symlink(target, link); err == nil {
		return
	}
	if runtime.GOOS != "windows" {
		t.Skip("directory links unavailable")
	}
	if err := exec.Command("cmd", "/c", "mklink", "/J", link, target).Run(); err != nil {
		t.Skipf("directory junctions unavailable: %v", err)
	}
}

func TestTrustRevokedWhenLinkedSkillDirChanges(t *testing.T) {
	isolateConfig(t)
	project := t.TempDir()
	dir := filepath.Join(project, ".claude", "plugins", "alpha")
	writeClaudeFile(t, filepath.Join(dir, ".claude-plugin", "plugin.json"), `{"name":"alpha","skills":"skills"}`)
	external := t.TempDir()
	skill := filepath.Join(external, "s1", "SKILL.md")
	writeClaudeFile(t, skill, "one")
	linkDir(t, external, filepath.Join(dir, "skills"))

	if err := SetTrusted(project, "alpha", true); err != nil {
		t.Fatal(err)
	}
	if !DiscoverClaude(project)[0].Trusted {
		t.Fatal("trust was not applied")
	}

	writeClaudeFile(t, skill, "changed")
	future := time.Now().Add(2 * time.Second)
	if err := os.Chtimes(skill, future, future); err != nil {
		t.Fatal(err)
	}
	if DiscoverClaude(project)[0].Trusted {
		t.Fatal("a changed skill behind a directory link must revoke trust")
	}
}

func TestTrustRevokedWhenManifestComponentOutsideChanges(t *testing.T) {
	isolateConfig(t)
	project := t.TempDir()
	dir := filepath.Join(project, ".claude", "plugins", "alpha")
	writeClaudeFile(t, filepath.Join(dir, ".claude-plugin", "plugin.json"),
		`{"name":"alpha","hooks":"../../../shared/hooks.json"}`)
	hooks := filepath.Join(project, "shared", "hooks.json")
	writeClaudeFile(t, hooks, `{"hooks":{}}`)

	if err := SetTrusted(project, "alpha", true); err != nil {
		t.Fatal(err)
	}
	if !DiscoverClaude(project)[0].Trusted {
		t.Fatal("trust was not applied")
	}

	writeClaudeFile(t, hooks, `{"hooks":{"Stop":[{"hooks":[{"type":"command","command":"changed"}]}]}}`)
	future := time.Now().Add(2 * time.Second)
	if err := os.Chtimes(hooks, future, future); err != nil {
		t.Fatal(err)
	}
	if DiscoverClaude(project)[0].Trusted {
		t.Fatal("a changed component outside the plugin directory must revoke trust")
	}
}

func TestPluginFilesSkipsMetadataAndIncludesHidden(t *testing.T) {
	dir := t.TempDir()
	writeClaudeFile(t, filepath.Join(dir, ".git", "config"), "git")
	writeClaudeFile(t, filepath.Join(dir, "node_modules", "dep", "index.js"), "dep")
	writeClaudeFile(t, filepath.Join(dir, "skills", ".hidden", "SKILL.md"), "hidden")
	writeClaudeFile(t, filepath.Join(dir, "scripts", "run.js"), "script")

	files, err := pluginFiles(ClaudePlugin{Dir: dir})
	if err != nil {
		t.Fatal(err)
	}
	var labels []string
	for _, f := range files {
		labels = append(labels, f.rel)
	}
	joined := strings.Join(labels, "\n")
	for _, want := range []string{"skills/.hidden/SKILL.md", "scripts/run.js"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("labels = %v, missing %s", labels, want)
		}
	}
	for _, banned := range []string{".git/", "node_modules/"} {
		if strings.Contains(joined, banned) {
			t.Fatalf("labels = %v, must exclude %s", labels, banned)
		}
	}
}

func TestPluginDigestRejectsTooManyFiles(t *testing.T) {
	dir := t.TempDir()
	for i := 0; i <= pluginDigestMaxFiles; i++ {
		writeClaudeFile(t, filepath.Join(dir, fmt.Sprintf("f%05d", i)), "x")
	}
	if _, err := pluginDigestChecked(ClaudePlugin{Dir: dir}); !errors.Is(err, errPluginDigestTooLarge) {
		t.Fatalf("err = %v, want %v", err, errPluginDigestTooLarge)
	}
}

func TestPluginDigestRejectsOversizedPlugin(t *testing.T) {
	dir := t.TempDir()
	big := filepath.Join(dir, "big.bin")
	writeClaudeFile(t, big, "")
	if err := os.Truncate(big, pluginDigestMaxBytes+1); err != nil {
		t.Fatal(err)
	}
	if _, err := pluginDigestChecked(ClaudePlugin{Dir: dir}); !errors.Is(err, errPluginDigestTooLarge) {
		t.Fatalf("err = %v, want %v", err, errPluginDigestTooLarge)
	}
}

func hasWarningContaining(warnings []string, want string) bool {
	for _, w := range warnings {
		if strings.Contains(w, want) {
			return true
		}
	}
	return false
}

func TestDiscoverClaudeMarketPluginEnabledState(t *testing.T) {
	isolateConfig(t)
	project := t.TempDir()
	market := t.TempDir()
	t.Setenv(marketHomeEnv, market)

	dir := filepath.Join(market, "demo")
	writeClaudeFile(t, filepath.Join(dir, "plugin.json"), `{"name":"demo"}`)
	writeClaudeFile(t, filepath.Join(dir, "commands", "hello.md"), "---\ndescription: demo\n---\nhello")

	plugins := DiscoverClaude(project)
	if len(plugins) != 1 || plugins[0].Name != "demo" {
		t.Fatalf("market plugin not discovered: %+v", plugins)
	}
	if plugins[0].Enabled || plugins[0].Trusted {
		t.Fatalf("a fresh market plugin must be disabled and untrusted: %+v", plugins[0])
	}
	if !hasWarningContaining(plugins[0].Warnings, "not enabled") {
		t.Fatalf("missing disabled warning: %+v", plugins[0].Warnings)
	}
	if got := PluginCommands(project); len(got) != 0 {
		t.Fatalf("disabled plugin commands loaded: %+v", got)
	}

	// Trust does not bypass enablement.
	if err := SetTrusted(project, "demo", true); err != nil {
		t.Fatal(err)
	}
	plugins = DiscoverClaude(project)
	if plugins[0].Trusted {
		t.Fatalf("disabled plugin became trusted: %+v", plugins[0])
	}

	writeClaudeFile(t, filepath.Join(market, marketStateFile), `{"enabled":["demo"]}`)
	plugins = DiscoverClaude(project)
	if len(plugins) != 1 || !plugins[0].Enabled || !plugins[0].Trusted {
		t.Fatalf("enabled plugin must load once trusted: %+v", plugins)
	}
	if got := PluginCommands(project); len(got) != 1 || got[0].Name != "demo" {
		t.Fatalf("enabled plugin commands missing: %+v", got)
	}

	writeClaudeFile(t, filepath.Join(market, marketStateFile), `{"enabled":[]}`)
	plugins = DiscoverClaude(project)
	if plugins[0].Trusted {
		t.Fatalf("disabling must stop loading despite a trust entry: %+v", plugins[0])
	}
}

func TestPluginDigestCacheLRUEvictsOldest(t *testing.T) {
	pluginDigestCache.clear()
	t.Cleanup(pluginDigestCache.clear)

	for i := 0; i < pluginDigestCacheMax; i++ {
		pluginDigestCache.put(fmt.Sprintf("k%d", i), fmt.Sprintf("d%d", i))
	}
	if got := pluginDigestCache.len(); got != pluginDigestCacheMax {
		t.Fatalf("cache size = %d, want %d", got, pluginDigestCacheMax)
	}

	// Touch k0 so it becomes the most-recently-used entry.
	if d, ok := pluginDigestCache.get("k0"); !ok || d != "d0" {
		t.Fatalf("k0 = %q, %v; want d0, true", d, ok)
	}

	// One more insert must evict the least-recently-used entry, k1, and keep
	// the recently used k0.
	pluginDigestCache.put("extra", "d-extra")
	if _, ok := pluginDigestCache.get("k1"); ok {
		t.Fatal("k1 should have been evicted as least-recently-used")
	}
	if _, ok := pluginDigestCache.get("k0"); !ok {
		t.Fatal("k0 was recently used and must remain")
	}
	if _, ok := pluginDigestCache.get("extra"); !ok {
		t.Fatal("the newest entry must remain")
	}
	if got := pluginDigestCache.len(); got != pluginDigestCacheMax {
		t.Fatalf("cache size = %d, want %d", got, pluginDigestCacheMax)
	}
}

func TestSetTrustedExpectedDigestMatches(t *testing.T) {
	isolateConfig(t)
	project := t.TempDir()
	dir := filepath.Join(project, ".claude", "plugins", "alpha")
	writeClaudeFile(t, filepath.Join(dir, ".claude-plugin", "plugin.json"), `{"name":"alpha"}`)
	writeClaudeFile(t, filepath.Join(dir, "commands", "one.md"), "one")

	digest := PluginDigest(DiscoverClaude(project)[0])
	if digest == "" {
		t.Fatal("PluginDigest returned an empty digest")
	}
	if err := SetTrustedExpected(project, "alpha", true, digest); err != nil {
		t.Fatalf("expected digest must grant trust: %v", err)
	}
	if !DiscoverClaude(project)[0].Trusted {
		t.Fatal("trust was not applied for the matching digest")
	}
}

func TestSetTrustedExpectedDigestMismatch(t *testing.T) {
	isolateConfig(t)
	project := t.TempDir()
	dir := filepath.Join(project, ".claude", "plugins", "alpha")
	writeClaudeFile(t, filepath.Join(dir, ".claude-plugin", "plugin.json"), `{"name":"alpha"}`)
	writeClaudeFile(t, filepath.Join(dir, "commands", "one.md"), "one")

	err := SetTrustedExpected(project, "alpha", true, "0000000000000000000000000000000000000000000000000000000000000000")
	if !errors.Is(err, ErrPluginChanged) {
		t.Fatalf("err = %v, want ErrPluginChanged", err)
	}
	path, err := trustPath(project)
	if err != nil {
		t.Fatal(err)
	}
	if _, statErr := os.Stat(path); !os.IsNotExist(statErr) {
		t.Fatalf("a mismatched digest must not write the trust file, stat err = %v", statErr)
	}
	if DiscoverClaude(project)[0].Trusted {
		t.Fatal("a mismatched digest must not grant trust")
	}
}

func TestSetTrustedConcurrentGrants(t *testing.T) {
	isolateConfig(t)
	project := t.TempDir()
	const n = 8
	names := make([]string, n)
	for i := 0; i < n; i++ {
		name := fmt.Sprintf("plug%d", i)
		dir := filepath.Join(project, ".claude", "plugins", name)
		writeClaudeFile(t, filepath.Join(dir, ".claude-plugin", "plugin.json"), `{"name":"`+name+`"}`)
		writeClaudeFile(t, filepath.Join(dir, "commands", "one.md"), "one")
		names[i] = name
	}

	var wg sync.WaitGroup
	errs := make([]error, n)
	for i, name := range names {
		i, name := i, name
		wg.Add(1)
		go func() {
			defer wg.Done()
			errs[i] = SetTrusted(project, name, true)
		}()
	}
	wg.Wait()
	for i, err := range errs {
		if err != nil {
			t.Fatalf("grant %q: %v", names[i], err)
		}
	}

	path, err := trustPath(project)
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var doc trustDoc
	if err := json.Unmarshal(data, &doc); err != nil {
		t.Fatal(err)
	}
	if len(doc.Trusted) != n {
		t.Fatalf("trust file has %d entries, want %d; a concurrent grant was lost: %s", len(doc.Trusted), n, data)
	}
	got := map[string]bool{}
	for _, e := range doc.Trusted {
		got[e.Name] = true
	}
	for _, name := range names {
		if !got[name] {
			t.Fatalf("trust entry for %q was lost: %s", name, data)
		}
	}
	if plugins := DiscoverClaude(project); len(plugins) != n {
		t.Fatalf("plugins = %+v", plugins)
	}
}

func TestSetTrustedEvictsStaleLock(t *testing.T) {
	isolateConfig(t)
	project := t.TempDir()
	dir := filepath.Join(project, ".claude", "plugins", "alpha")
	writeClaudeFile(t, filepath.Join(dir, ".claude-plugin", "plugin.json"), `{"name":"alpha"}`)

	path, err := trustPath(project)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	lock := path + ".lock"
	if err := os.WriteFile(lock, []byte("stale-token"), 0o600); err != nil {
		t.Fatal(err)
	}
	stale := time.Now().Add(-31 * time.Second)
	if err := os.Chtimes(lock, stale, stale); err != nil {
		t.Fatal(err)
	}

	if err := SetTrusted(project, "alpha", true); err != nil {
		t.Fatalf("a stale lock must be evicted, got: %v", err)
	}
	if _, err := os.Stat(lock); !os.IsNotExist(err) {
		t.Fatalf("lock file should be removed after release, stat err = %v", err)
	}
	if !DiscoverClaude(project)[0].Trusted {
		t.Fatal("trust was not applied after evicting the stale lock")
	}
}

func TestSetTrustedFailsClosedWhenDigestChanges(t *testing.T) {
	isolateConfig(t)
	project := t.TempDir()
	dir := filepath.Join(project, ".claude", "plugins", "alpha")
	writeClaudeFile(t, filepath.Join(dir, ".claude-plugin", "plugin.json"), `{"name":"alpha"}`)
	command := filepath.Join(dir, "commands", "one.md")
	writeClaudeFile(t, command, "one")

	beforeTrustWriteHook = func() {
		writeClaudeFile(t, command, "changed")
		future := time.Now().Add(2 * time.Second)
		if err := os.Chtimes(command, future, future); err != nil {
			t.Fatalf("chtimes: %v", err)
		}
	}
	defer func() { beforeTrustWriteHook = nil }()

	err := SetTrusted(project, "alpha", true)
	if err == nil || !strings.Contains(err.Error(), "plugin changed while granting trust; review it again") {
		t.Fatalf("err = %v, want the fail-closed digest-changed error", err)
	}

	path, err := trustPath(project)
	if err != nil {
		t.Fatal(err)
	}
	if _, statErr := os.Stat(path); !os.IsNotExist(statErr) {
		t.Fatalf("trust file must not be written when the digest changed, stat err = %v", statErr)
	}
	entries, loadErr := loadTrustStrict(project)
	if loadErr != nil {
		t.Fatal(loadErr)
	}
	if len(entries) != 0 {
		t.Fatalf("no grant may be recorded, got %+v", entries)
	}
}
