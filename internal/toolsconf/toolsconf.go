package toolsconf

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/nemuio-o/createcode/internal/config"
)

type Config struct {
	Version   int                       `json:"version"`
	Search    SearchConfig              `json:"search"`
	Agents    map[string]AgentConfig    `json:"agents"`
	Providers map[string]ProviderConfig `json:"providers"`
	Tools     []ToolConfig              `json:"tools"`
}

type SearchConfig struct {
	Provider string `json:"provider"`
}

type AgentConfig struct {
	Search string `json:"search"`
}

type ProviderConfig struct {
	Type         string            `json:"type"`
	URL          string            `json:"url"`
	Method       string            `json:"method"`
	APIKey       string            `json:"apiKey"`
	Lang         string            `json:"lang"`
	Country      string            `json:"country"`
	Query        map[string]string `json:"query"`
	Headers      map[string]string `json:"headers"`
	Results      ResultsConfig     `json:"results"`
	AllowDomains []string          `json:"allowDomains"`
}

type ResultsConfig struct {
	Path    string `json:"path"`
	Title   string `json:"title"`
	URL     string `json:"url"`
	Snippet string `json:"snippet"`
}

type ToolConfig struct {
	Name             string            `json:"name"`
	Description      string            `json:"description"`
	Parameters       json.RawMessage   `json:"parameters"`
	Method           string            `json:"method"`
	URL              string            `json:"url"`
	Body             string            `json:"body"`
	Query            map[string]string `json:"query"`
	Headers          map[string]string `json:"headers"`
	AllowDomains     []string          `json:"allowDomains"`
	RequiresApproval *bool             `json:"requiresApproval"`
}

// Load merges the user and project tools.json files. The project file wins per
// provider, agent key and tool name.
func Load(projectDir string) (Config, error) {
	var merged Config
	userCfg, ok, err := readToolsFile(userConfigPath())
	if err != nil {
		return Config{}, err
	}
	if ok {
		mergeInto(&merged, userCfg)
	}
	projectCfg, ok, err := readToolsFile(projectConfigPath(projectDir))
	if err != nil {
		return Config{}, err
	}
	if ok {
		mergeInto(&merged, projectCfg)
	}
	return merged, nil
}

func userConfigPath() string {
	if base := config.UserConfigPath(); base != "" {
		return filepath.Join(filepath.Dir(base), "tools.json")
	}
	return ""
}

func projectConfigPath(dir string) string {
	if dir == "" {
		wd, err := os.Getwd()
		if err != nil {
			return ""
		}
		dir = wd
	}
	return filepath.Join(dir, ".createcode", "tools.json")
}

func readToolsFile(path string) (Config, bool, error) {
	if path == "" {
		return Config{}, false, nil
	}
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return Config{}, false, nil
	}
	if err != nil {
		return Config{}, false, fmt.Errorf("%s: %w", path, err)
	}
	var cfg Config
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&cfg); err != nil {
		return Config{}, false, fmt.Errorf("%s: %w", path, err)
	}
	if cfg.Version != 1 {
		return Config{}, false, fmt.Errorf("%s: unsupported version %d (want 1)", path, cfg.Version)
	}
	return cfg, true, nil
}

func mergeInto(dst *Config, src Config) {
	if src.Version != 0 {
		dst.Version = src.Version
	}
	if src.Search.Provider != "" {
		dst.Search.Provider = src.Search.Provider
	}
	if len(src.Agents) > 0 {
		if dst.Agents == nil {
			dst.Agents = map[string]AgentConfig{}
		}
		for name, agent := range src.Agents {
			dst.Agents[name] = agent
		}
	}
	if len(src.Providers) > 0 {
		if dst.Providers == nil {
			dst.Providers = map[string]ProviderConfig{}
		}
		for name, provider := range src.Providers {
			dst.Providers[name] = provider
		}
	}
	for _, t := range src.Tools {
		replaced := false
		for i := range dst.Tools {
			if dst.Tools[i].Name == t.Name {
				dst.Tools[i] = t
				replaced = true
				break
			}
		}
		if !replaced {
			dst.Tools = append(dst.Tools, t)
		}
	}
}

var envNameRe = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// Resolve expands ${env:NAME} references and rejects every other ${...} form.
func Resolve(s string) (string, error) {
	var b strings.Builder
	rest := s
	for {
		start := strings.Index(rest, "${")
		if start < 0 {
			b.WriteString(rest)
			return b.String(), nil
		}
		b.WriteString(rest[:start])
		rest = rest[start:]
		end := strings.IndexByte(rest, '}')
		if end < 0 {
			return "", fmt.Errorf("unterminated ${...} reference")
		}
		expr := rest[2:end]
		name, ok := strings.CutPrefix(expr, "env:")
		if !ok {
			return "", fmt.Errorf("unsupported reference ${%s}: only ${env:NAME} is allowed", expr)
		}
		if !envNameRe.MatchString(name) {
			return "", fmt.Errorf("invalid environment variable name %q", name)
		}
		value, ok := os.LookupEnv(name)
		if !ok {
			return "", fmt.Errorf("environment variable %s is not set", name)
		}
		b.WriteString(value)
		rest = rest[end+1:]
	}
}

// ResolveSecrets expands ${env:...} in provider and tool fields without
// mutating the input config.
func ResolveSecrets(cfg Config) (Config, error) {
	out := cfg
	out.Providers = make(map[string]ProviderConfig, len(cfg.Providers))
	for name, p := range cfg.Providers {
		var err error
		if p.APIKey, err = Resolve(p.APIKey); err != nil {
			return Config{}, fmt.Errorf("provider %q apiKey: %w", name, err)
		}
		if p.URL, err = Resolve(p.URL); err != nil {
			return Config{}, fmt.Errorf("provider %q url: %w", name, err)
		}
		if p.Headers, err = resolveMap(p.Headers); err != nil {
			return Config{}, fmt.Errorf("provider %q headers: %w", name, err)
		}
		if p.Query, err = resolveMap(p.Query); err != nil {
			return Config{}, fmt.Errorf("provider %q query: %w", name, err)
		}
		out.Providers[name] = p
	}
	out.Tools = make([]ToolConfig, len(cfg.Tools))
	for i := range cfg.Tools {
		t := cfg.Tools[i]
		var err error
		if t.URL, err = Resolve(t.URL); err != nil {
			return Config{}, fmt.Errorf("tool %q url: %w", t.Name, err)
		}
		if t.Body, err = Resolve(t.Body); err != nil {
			return Config{}, fmt.Errorf("tool %q body: %w", t.Name, err)
		}
		if t.Headers, err = resolveMap(t.Headers); err != nil {
			return Config{}, fmt.Errorf("tool %q headers: %w", t.Name, err)
		}
		if t.Query, err = resolveMap(t.Query); err != nil {
			return Config{}, fmt.Errorf("tool %q query: %w", t.Name, err)
		}
		out.Tools[i] = t
	}
	return out, nil
}

func resolveMap(in map[string]string) (map[string]string, error) {
	if in == nil {
		return nil, nil
	}
	out := make(map[string]string, len(in))
	for k, v := range in {
		resolved, err := Resolve(v)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", k, err)
		}
		out[k] = resolved
	}
	return out, nil
}
