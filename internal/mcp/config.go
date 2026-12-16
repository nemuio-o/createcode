package mcp

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/nemuio-o/createcode/internal/config"
	"github.com/nemuio-o/createcode/internal/plugin"
)

type Loaded struct {
	Config   Config
	Warnings []string
}

func Resolve(root string) Loaded {
	servers, warnings := resolveRaw(root)
	out := Loaded{Config: Config{Servers: servers}, Warnings: warnings}

	trust := LoadTrust(root)
	for name, sc := range out.Config.Servers {

		if sc.Source != SourceCreateCodeGen {
			sc.Trusted = false
		}
		sc.RawCommand = sc.Command
		sc.RawArgs = append([]string(nil), sc.Args...)
		sc.RawURL = sc.URL
		sc.RawEnv = cloneStrings(sc.Env)
		if sc.RawEnv == nil {
			sc.RawEnv = map[string]string{}
		}
		sc.RawHeaders = cloneStrings(sc.Headers)
		if sc.RawHeaders == nil {
			sc.RawHeaders = map[string]string{}
		}

		digest := DefinitionDigest(sc)
		expanded, warnings := expandServer(sc)
		out.Warnings = append(out.Warnings, prefixWarnings(name, warnings)...)
		sc = expanded
		if sc.Source == SourceCreateCodeGen {
			secretWarnings := applyServerSecrets(name, &sc)
			out.Warnings = append(out.Warnings, prefixWarnings(name, secretWarnings)...)
		}
		sc.Trusted = isTrusted(trust, sc, name, digest)
		if !nativeSource(sc.Source) && trust.ExternallyDisabled(sc.Source, name) {
			sc.Disabled = true
		}
		out.Config.Servers[name] = sc
	}
	return out
}

func Inspect(root string) Loaded {
	servers, warnings := resolveRaw(root)
	out := Loaded{Config: Config{Servers: servers}, Warnings: warnings}
	trust := LoadTrust(root)
	for name, sc := range out.Config.Servers {
		if sc.Source != SourceCreateCodeGen {
			sc.Trusted = false
		}
		sc.Trusted = isTrusted(trust, sc, name, DefinitionDigest(sc))
		if !nativeSource(sc.Source) && trust.ExternallyDisabled(sc.Source, name) {
			sc.Disabled = true
		}
		out.Config.Servers[name] = sc
	}
	return out
}

// isTrusted decides from the user's own file alone for a server defined there,
// so turning it off in one folder is not undone by trust saved for another.
// Every other source is trusted per folder and bound to its definition.
func isTrusted(trust TrustList, sc ServerConfig, name, digest string) bool {
	if sc.Source == SourceCreateCodeGen {
		return sc.Trusted
	}
	return trust.Matches(sc.Source, name, digest)
}

func cloneStrings(in map[string]string) map[string]string {
	if in == nil {
		return nil
	}
	out := make(map[string]string, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}

// applyServerSecrets fills secret env and header values for the user-owned
// definition only. Secret values are never expanded.
func applyServerSecrets(serverName string, sc *ServerConfig) []string {
	if len(sc.SecretEnv) == 0 && len(sc.SecretHeaders) == 0 {
		return nil
	}
	store, err := config.LoadSecrets()
	if err != nil {
		return []string{"secret store could not be read"}
	}
	var warnings []string
	for _, key := range sc.SecretEnv {
		value, ok := store[SecretRef(serverName, "env", key)]
		if !ok || strings.TrimSpace(value) == "" {
			warnings = append(warnings, fmt.Sprintf("secret for env %s is not set", key))
			continue
		}
		if sc.Env == nil {
			sc.Env = map[string]string{}
		}
		sc.Env[key] = value
	}
	for _, key := range sc.SecretHeaders {
		value, ok := store[SecretRef(serverName, "header", key)]
		if !ok || strings.TrimSpace(value) == "" {
			warnings = append(warnings, fmt.Sprintf("secret for header %s is not set", key))
			continue
		}
		if sc.Headers == nil {
			sc.Headers = map[string]string{}
		}
		sc.Headers[key] = value
	}
	return warnings
}

func resolveRaw(root string) (map[string]ServerConfig, []string) {
	servers := map[string]ServerConfig{}
	var warnings []string
	seenSource := map[string]string{}

	merge := func(source string, defs map[string]ServerConfig, from string) {
		names := make([]string, 0, len(defs))
		for n := range defs {
			names = append(names, n)
		}
		sort.Strings(names)
		for _, name := range names {
			sc := defs[name]
			if prev, ok := seenSource[name]; ok && prev != source {
				warnings = append(warnings, fmt.Sprintf("%s: %q overrides definition from %s", from, name, prev))
			}
			sc.Source = source
			seenSource[name] = source
			servers[name] = sc
		}
	}

	merge(SourcePlugin, readPlugins(root, &warnings), "plugins")

	home, _ := os.UserHomeDir()
	if home != "" {
		merge(SourceCreateCodeGen, readNative(filepath.Join(home, ".createcode", "mcp.json")), "~/.createcode/mcp.json")
		merge(SourceClaudeUser, readClaudeUser(filepath.Join(home, ".claude.json"), &warnings), "~/.claude.json")
		if appData, err := os.UserConfigDir(); err == nil {
			merge(SourceClaudeDesktop, readClaude(filepath.Join(appData, "Claude", "claude_desktop_config.json"), &warnings), "claude_desktop_config.json")
		}
	}
	merge(SourceClaudeProject, readClaude(filepath.Join(root, ".mcp.json"), &warnings), ".mcp.json")
	merge(SourceOpencode, readOpencode(root), "opencode.json")
	merge(SourceCreateCode, readNative(configPath(root)), ".createcode/mcp.json")
	return servers, warnings
}

func rawServer(root, source, name string) (ServerConfig, bool) {
	servers, _ := resolveRaw(root)
	sc, ok := servers[name]
	if !ok || sc.Source != source {
		return ServerConfig{}, false
	}
	return sc, true
}

func nativeSource(source string) bool {
	return source == SourceCreateCode || source == SourceCreateCodeGen
}

func (l Loaded) Entries() []Entry { return Entries(l.Config) }

func readPlugins(root string, warnings ...*[]string) map[string]ServerConfig {
	var dst *[]string
	if len(warnings) > 0 {
		dst = warnings[0]
	}
	out := map[string]ServerConfig{}
	for _, p := range plugin.DiscoverClaude(root, plugin.UserRoots()...) {
		if !p.Trusted || p.MCPServersPath == "" {
			continue
		}
		data, err := os.ReadFile(p.MCPServersPath)
		if err != nil {
			continue
		}
		var f claudeFile
		if err := json.Unmarshal(stripJSONC(data), &f); err != nil {
			warn(dst, fmt.Sprintf("plugin %q: invalid mcpServers file: %v", p.Name, err))
			continue
		}
		var fileWarnings []string
		servers := normalizeClaude(f.MCPServers, &fileWarnings)
		for _, w := range fileWarnings {
			warn(dst, fmt.Sprintf("plugin %q: %s", p.Name, w))
		}
		for name, sc := range servers {
			out[p.Name+":"+name] = sc
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func readNative(path string) map[string]ServerConfig {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var cfg Config
	if json.Unmarshal(data, &cfg) != nil || cfg.Servers == nil {
		return nil
	}
	return cfg.Servers
}

type claudeFile struct {
	MCPServers map[string]claudeServer `json:"mcpServers"`
}

type claudeServer struct {
	Type       string            `json:"type"`
	Command    string            `json:"command"`
	Args       []string          `json:"args"`
	Env        map[string]string `json:"env"`
	URL        string            `json:"url"`
	Headers    map[string]string `json:"headers"`
	TimeoutMS  int               `json:"timeout"`
	AlwaysLoad bool              `json:"alwaysLoad"`
}

func readClaudeUser(path string, warnings *[]string) map[string]ServerConfig {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var f claudeFile
	if json.Unmarshal(data, &f) != nil {
		return nil
	}
	return normalizeClaude(f.MCPServers, warnings)
}

func readClaude(path string, warnings *[]string) map[string]ServerConfig {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var f claudeFile
	if json.Unmarshal(stripJSONC(data), &f) != nil {
		return nil
	}
	return normalizeClaude(f.MCPServers, warnings)
}

func normalizeClaude(in map[string]claudeServer, warnings *[]string) map[string]ServerConfig {
	if len(in) == 0 {
		return nil
	}
	out := make(map[string]ServerConfig, len(in))
	for name, e := range in {
		sc := ServerConfig{
			Command: e.Command,
			Args:    e.Args,
			Env:     e.Env,
			Headers: e.Headers,
			URL:     e.URL,
		}
		if e.TimeoutMS > 0 {
			sc.TimeoutSeconds = (e.TimeoutMS + 999) / 1000
		}
		typ := strings.ToLower(strings.TrimSpace(e.Type))
		switch typ {
		case "":
			if e.URL != "" && e.Command == "" {

				warn(warnings, fmt.Sprintf("%q has a url but no type; skipped", name))
				continue
			}
			typ = "stdio"
		case "streamable-http", "streamablehttp":
			typ = "http"
		case "ws", "websocket":
			warn(warnings, fmt.Sprintf("%q uses the unsupported ws transport; skipped", name))
			continue
		}
		sc.Type = typ
		out[name] = sc
	}
	return out
}

type opencodeFile struct {
	MCP map[string]opencodeServer `json:"mcp"`
}

type opencodeServer struct {
	Type        string            `json:"type"`
	Command     []string          `json:"command"`
	Environment map[string]string `json:"environment"`
	Enabled     *bool             `json:"enabled"`
	URL         string            `json:"url"`
	Headers     map[string]string `json:"headers"`
}

func readOpencode(root string) map[string]ServerConfig {
	var f opencodeFile
	found := false
	for _, name := range []string{"opencode.jsonc", "opencode.json"} {
		data, err := os.ReadFile(filepath.Join(root, name))
		if err != nil {
			continue
		}
		if json.Unmarshal(stripJSONC(data), &f) == nil {
			found = true
			break
		}
	}
	if !found || len(f.MCP) == 0 {
		return nil
	}
	out := make(map[string]ServerConfig, len(f.MCP))
	for name, e := range f.MCP {
		sc := ServerConfig{Headers: e.Headers}
		switch strings.ToLower(e.Type) {
		case "local":
			if len(e.Command) == 0 {
				continue
			}
			sc.Type = "stdio"
			sc.Command = e.Command[0]
			sc.Args = e.Command[1:]
			sc.Env = e.Environment
		case "remote":
			sc.Type = "http"
			sc.URL = e.URL
		default:
			continue
		}
		if e.Enabled != nil && !*e.Enabled {
			sc.Disabled = true
		}
		out[name] = sc
	}
	return out
}

func warn(dst *[]string, msg string) {
	if dst != nil {
		*dst = append(*dst, msg)
	}
}

func prefixWarnings(name string, in []string) []string {
	out := make([]string, 0, len(in))
	for _, w := range in {
		out = append(out, name+": "+w)
	}
	return out
}

var (
	varPattern  = regexp.MustCompile(`\$\{([A-Za-z_][A-Za-z0-9_]*)(?::-([^}]*))?\}`)
	opencodeEnv = regexp.MustCompile(`\{env:([A-Za-z_][A-Za-z0-9_]*)\}`)
)

func expandServer(sc ServerConfig) (ServerConfig, []string) {
	var warnings []string
	expand := func(v string) string {
		v = varPattern.ReplaceAllStringFunc(v, func(m string) string {
			sub := varPattern.FindStringSubmatch(m)
			val, ok := os.LookupEnv(sub[1])
			if ok {
				return val
			}
			if sub[2] != "" || strings.Contains(m, ":-") {
				return sub[2]
			}
			warnings = append(warnings, fmt.Sprintf("environment variable %s is not set", sub[1]))
			return ""
		})
		v = opencodeEnv.ReplaceAllStringFunc(v, func(m string) string {
			name := opencodeEnv.FindStringSubmatch(m)[1]
			val, ok := os.LookupEnv(name)
			if !ok {
				warnings = append(warnings, fmt.Sprintf("environment variable %s is not set", name))
				return ""
			}
			return val
		})
		return v
	}
	sc.Command = expand(sc.Command)
	sc.URL = expand(sc.URL)
	for i := range sc.Args {
		sc.Args[i] = expand(sc.Args[i])
	}
	if len(sc.Env) > 0 {
		env := make(map[string]string, len(sc.Env))
		for k, v := range sc.Env {
			env[k] = expand(v)
		}
		sc.Env = env
	}
	if len(sc.Headers) > 0 {
		h := make(map[string]string, len(sc.Headers))
		for k, v := range sc.Headers {
			h[k] = expand(v)
		}
		sc.Headers = h
	}
	return sc, warnings
}

func stripJSONC(in []byte) []byte {
	out := make([]byte, 0, len(in))
	inString := false
	escaped := false
	for i := 0; i < len(in); i++ {
		c := in[i]
		if inString {
			out = append(out, c)
			if escaped {
				escaped = false
			} else if c == '\\' {
				escaped = true
			} else if c == '"' {
				inString = false
			}
			continue
		}
		switch c {
		case '"':
			inString = true
			out = append(out, c)
		case '/':
			if i+1 < len(in) && in[i+1] == '/' {
				for i < len(in) && in[i] != '\n' {
					i++
				}
				if i < len(in) {
					out = append(out, '\n')
				}
				continue
			}
			if i+1 < len(in) && in[i+1] == '*' {
				i += 2
				for i+1 < len(in) && !(in[i] == '*' && in[i+1] == '/') {
					i++
				}
				i++
				continue
			}
			out = append(out, c)
		default:
			out = append(out, c)
		}
	}
	return out
}
