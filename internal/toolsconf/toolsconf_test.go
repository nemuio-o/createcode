package toolsconf

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func setHome(t *testing.T, dir string) {
	t.Helper()
	t.Setenv("HOME", dir)
	t.Setenv("USERPROFILE", dir)
	t.Setenv("CREATECODE_USER_CONFIG", "")
}

func writeTools(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func userToolsPath(home string) string {
	return filepath.Join(home, ".createcode", "tools.json")
}

func projectToolsPath(dir string) string {
	return filepath.Join(dir, ".createcode", "tools.json")
}

func TestLoadMissingFiles(t *testing.T) {
	home := t.TempDir()
	setHome(t, home)
	cfg, err := Load(t.TempDir())
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.Version != 0 || len(cfg.Providers) != 0 || len(cfg.Tools) != 0 || cfg.Search.Provider != "" {
		t.Fatalf("cfg = %+v, want zero config", cfg)
	}
}

func TestLoadPrecedenceAndMerge(t *testing.T) {
	home := t.TempDir()
	project := t.TempDir()
	setHome(t, home)
	writeTools(t, userToolsPath(home), `{
  "version": 1,
  "search": {"provider": "brave"},
  "agents": {"reviewer": {"search": "searxng"}, "builder": {"search": "brave"}},
  "providers": {
    "brave": {"type": "brave", "apiKey": "USER"},
    "user-only": {"type": "searxng", "url": "http://user.local"}
  },
  "tools": [
    {"name": "one", "description": "user one", "parameters": {}, "url": "https://a.example.com"},
    {"name": "two", "description": "user two", "parameters": {}, "url": "https://b.example.com"}
  ]
}`)
	writeTools(t, projectToolsPath(project), `{
  "version": 1,
  "search": {"provider": "searxng"},
  "agents": {"reviewer": {"search": "corp"}},
  "providers": {"brave": {"type": "brave", "apiKey": "PROJECT"}},
  "tools": [
    {"name": "one", "description": "project one", "parameters": {}, "url": "https://c.example.com"}
  ]
}`)

	cfg, err := Load(project)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.Search.Provider != "searxng" {
		t.Errorf("Search.Provider = %q, want searxng", cfg.Search.Provider)
	}
	if got := cfg.Providers["brave"].APIKey; got != "PROJECT" {
		t.Errorf("brave apiKey = %q, want PROJECT", got)
	}
	if got := cfg.Providers["user-only"].URL; got != "http://user.local" {
		t.Errorf("user-only url = %q, want http://user.local", got)
	}
	if cfg.Agents["reviewer"].Search != "corp" || cfg.Agents["builder"].Search != "brave" {
		t.Errorf("agents = %+v, want reviewer=corp builder=brave", cfg.Agents)
	}
	if len(cfg.Tools) != 2 {
		t.Fatalf("tools = %+v, want 2", cfg.Tools)
	}
	if cfg.Tools[0].Description != "project one" || cfg.Tools[1].Name != "two" {
		t.Errorf("tools = %+v, want merged by name", cfg.Tools)
	}
}

func TestLoadUnknownField(t *testing.T) {
	home := t.TempDir()
	setHome(t, home)
	writeTools(t, userToolsPath(home), `{"version": 1, "unknown": true}`)
	if _, err := Load(t.TempDir()); err == nil || !strings.Contains(err.Error(), "unknown field") {
		t.Fatalf("Load err = %v, want unknown field error", err)
	}
}

func TestLoadBadVersion(t *testing.T) {
	home := t.TempDir()
	setHome(t, home)
	writeTools(t, userToolsPath(home), `{"version": 2}`)
	if _, err := Load(t.TempDir()); err == nil || !strings.Contains(err.Error(), "unsupported version") {
		t.Fatalf("Load err = %v, want version error", err)
	}
}

func validConfig() Config {
	return Config{
		Version: 1,
		Search:  SearchConfig{Provider: "brave"},
		Providers: map[string]ProviderConfig{
			"brave": {Type: "brave", APIKey: "key"},
			"local": {Type: "searxng", URL: "http://127.0.0.1:8080"},
			"corp": {
				Type:         "http",
				Method:       "GET",
				URL:          "https://search.internal/api",
				Query:        map[string]string{"q": "{{query}}"},
				Results:      ResultsConfig{Path: "hits", Title: "t", URL: "u", Snippet: "s"},
				AllowDomains: []string{"search.internal"},
			},
		},
		Tools: []ToolConfig{{
			Name:         "internal_lookup",
			Description:  "Look up a record.",
			Parameters:   json.RawMessage(`{"type":"object","properties":{"id":{"type":"string"}},"required":["id"]}`),
			Method:       "POST",
			URL:          "https://api.internal/lookup",
			Body:         `{"id":"{{id}}"}`,
			AllowDomains: []string{"api.internal"},
		}},
	}
}

func TestValidateValid(t *testing.T) {
	if err := Validate(validConfig()); err != nil {
		t.Fatalf("Validate: %v", err)
	}
	if err := (Config{}).Validate(); err != nil {
		t.Fatalf("Validate zero config: %v", err)
	}
}

func TestValidateProblems(t *testing.T) {
	cases := []struct {
		name string
		edit func(*Config)
		want string
	}{
		{"bad version", func(c *Config) { c.Version = 2 }, "version must be 1"},
		{"unknown type", func(c *Config) { p := c.Providers["brave"]; p.Type = "bing"; c.Providers["brave"] = p }, "unknown type"},
		{"missing key", func(c *Config) { p := c.Providers["brave"]; p.APIKey = ""; c.Providers["brave"] = p }, "apiKey is required"},
		{"http missing results", func(c *Config) {
			p := c.Providers["corp"]
			p.Results = ResultsConfig{}
			c.Providers["corp"] = p
		}, "results.path is required"},
		{"tool bad name", func(c *Config) { c.Tools[0].Name = "Bad-Name" }, "name must match"},
		{"tool duplicate", func(c *Config) { c.Tools = append(c.Tools, c.Tools[0]) }, "duplicate name"},
		{"parameters array", func(c *Config) { c.Tools[0].Parameters = json.RawMessage(`[]`) }, "parameters must be a JSON object"},
		{"bad scheme", func(c *Config) { c.Tools[0].URL = "ftp://api.internal/x" }, "scheme must be http or https"},
		{"domain mismatch", func(c *Config) { c.Tools[0].URL = "https://evil.example/x" }, "not covered by allowDomains"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			cfg := validConfig()
			c.edit(&cfg)
			err := cfg.Validate()
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("Validate err = %v, want %q", err, c.want)
			}
		})
	}
}

func TestValidateJoinsProblems(t *testing.T) {
	cfg := validConfig()
	cfg.Version = 2
	cfg.Tools[0].Name = "Bad"
	err := cfg.Validate()
	if err == nil || !strings.Contains(err.Error(), "; ") {
		t.Fatalf("Validate err = %v, want joined problems", err)
	}
}

func TestResolve(t *testing.T) {
	t.Setenv("TOK", "s3cret")
	got, err := Resolve("Bearer ${env:TOK}")
	if err != nil || got != "Bearer s3cret" {
		t.Fatalf("Resolve = %q, %v", got, err)
	}
	if got, err := Resolve("plain $HOME text"); err != nil || got != "plain $HOME text" {
		t.Fatalf("Resolve literal = %q, %v", got, err)
	}
	if _, err := Resolve("${env:NOT_SET_ANYWHERE}"); err == nil || !strings.Contains(err.Error(), "not set") {
		t.Fatalf("Resolve unset err = %v", err)
	}
	if _, err := Resolve("${file:/tmp/x}"); err == nil || !strings.Contains(err.Error(), "only ${env:NAME}") {
		t.Fatalf("Resolve unsupported err = %v", err)
	}
	if _, err := Resolve("${env:TOK"); err == nil {
		t.Fatal("Resolve unterminated = nil error")
	}
}

func TestResolveSecrets(t *testing.T) {
	t.Setenv("KEY", "provider-key")
	t.Setenv("TOK", "tool-token")
	t.Setenv("URL", "https://api.internal/lookup")
	cfg := validConfig()
	cfg.Providers["brave"] = ProviderConfig{Type: "brave", APIKey: "${env:KEY}"}
	cfg.Providers["corp"] = ProviderConfig{
		Type:         "http",
		URL:          "https://search.internal/api",
		Query:        map[string]string{"token": "${env:TOK}"},
		Headers:      map[string]string{"Authorization": "Bearer ${env:TOK}"},
		Results:      ResultsConfig{Path: "hits", Title: "t", URL: "u"},
		AllowDomains: []string{"search.internal"},
	}
	cfg.Tools = []ToolConfig{{
		Name:         "lookup",
		Description:  "d",
		Parameters:   json.RawMessage(`{"type":"object"}`),
		URL:          "${env:URL}",
		Body:         `{"token":"${env:TOK}"}`,
		Query:        map[string]string{"k": "${env:KEY}"},
		Headers:      map[string]string{"Authorization": "Bearer ${env:TOK}"},
		AllowDomains: []string{"api.internal"},
	}}
	out, err := ResolveSecrets(cfg)
	if err != nil {
		t.Fatalf("ResolveSecrets: %v", err)
	}
	if out.Providers["brave"].APIKey != "provider-key" {
		t.Errorf("brave key = %q", out.Providers["brave"].APIKey)
	}
	if out.Providers["corp"].Headers["Authorization"] != "Bearer tool-token" {
		t.Errorf("corp header = %q", out.Providers["corp"].Headers["Authorization"])
	}
	if out.Tools[0].URL != "https://api.internal/lookup" || out.Tools[0].Body != `{"token":"tool-token"}` {
		t.Errorf("tool = %+v", out.Tools[0])
	}
	if cfg.Providers["brave"].APIKey != "${env:KEY}" {
		t.Error("ResolveSecrets mutated its input")
	}
	cfg.Providers["brave"] = ProviderConfig{Type: "brave", APIKey: "${env:UNSET_KEY_XYZ}"}
	if _, err := ResolveSecrets(cfg); err == nil {
		t.Fatal("ResolveSecrets with unset env = nil error")
	}
}
