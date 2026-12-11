package toolsconf

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"sort"
	"strings"

	"github.com/nemuio-o/createcode/internal/netguard"
)

var toolNameRe = regexp.MustCompile(`^[a-z0-9_]{1,40}$`)

// Validate checks the merged config and reports every problem in one error.
func Validate(cfg Config) error { return cfg.Validate() }

func (cfg Config) Validate() error {
	var problems []string
	if cfg.Version != 1 && !cfg.empty() {
		problems = append(problems, fmt.Sprintf("version must be 1, got %d", cfg.Version))
	}
	for _, name := range sortedKeys(cfg.Providers) {
		validateProvider(name, cfg.Providers[name], &problems)
	}
	seen := map[string]bool{}
	for _, t := range cfg.Tools {
		validateTool(t, seen, &problems)
	}
	if len(problems) > 0 {
		return errors.New(strings.Join(problems, "; "))
	}
	return nil
}

func (cfg Config) empty() bool {
	return cfg.Version == 0 && cfg.Search.Provider == "" && len(cfg.Agents) == 0 && len(cfg.Providers) == 0 && len(cfg.Tools) == 0
}

func validateProvider(name string, p ProviderConfig, problems *[]string) {
	if strings.TrimSpace(name) == "" {
		*problems = append(*problems, "provider name is required")
	}
	prefix := fmt.Sprintf("provider %q", name)
	kind := strings.ToLower(strings.TrimSpace(p.Type))
	switch kind {
	case "brave", "tavily", "exa":
		if strings.TrimSpace(p.APIKey) == "" {
			*problems = append(*problems, prefix+": apiKey is required")
		}
	case "searxng":
		if strings.TrimSpace(p.URL) == "" {
			*problems = append(*problems, prefix+": url is required")
		}
	case "http":
		if strings.TrimSpace(p.URL) == "" {
			*problems = append(*problems, prefix+": url is required")
		}
		if strings.TrimSpace(p.Results.Path) == "" {
			*problems = append(*problems, prefix+": results.path is required")
		}
		if strings.TrimSpace(p.Results.Title) == "" {
			*problems = append(*problems, prefix+": results.title is required")
		}
		if strings.TrimSpace(p.Results.URL) == "" {
			*problems = append(*problems, prefix+": results.url is required")
		}
		if method := strings.ToUpper(strings.TrimSpace(p.Method)); method != "" && method != "GET" && method != "POST" {
			*problems = append(*problems, fmt.Sprintf("%s: method must be GET or POST, got %q", prefix, p.Method))
		}
	case "":
		*problems = append(*problems, prefix+": type is required")
	default:
		*problems = append(*problems, fmt.Sprintf("%s: unknown type %q (want brave, tavily, exa, searxng, http)", prefix, p.Type))
	}
	if strings.TrimSpace(p.URL) != "" {
		validateURL(prefix, p.URL, p.AllowDomains, problems)
	}
}

func validateTool(t ToolConfig, seen map[string]bool, problems *[]string) {
	name := strings.TrimSpace(t.Name)
	prefix := "tool"
	if name != "" {
		prefix = fmt.Sprintf("tool %q", name)
		if !toolNameRe.MatchString(name) {
			*problems = append(*problems, fmt.Sprintf("%s: name must match [a-z0-9_]{1,40}", prefix))
		}
		if seen[name] {
			*problems = append(*problems, fmt.Sprintf("%s: duplicate name", prefix))
		}
		seen[name] = true
	} else {
		*problems = append(*problems, "tool: name is required")
	}
	if strings.TrimSpace(t.Description) == "" {
		*problems = append(*problems, prefix+": description is required")
	}
	if len(t.Parameters) == 0 {
		*problems = append(*problems, prefix+": parameters is required")
	} else if !isJSONObject(t.Parameters) {
		*problems = append(*problems, prefix+": parameters must be a JSON object")
	}
	if strings.TrimSpace(t.URL) == "" {
		*problems = append(*problems, prefix+": url is required")
	} else {
		validateURL(prefix, t.URL, t.AllowDomains, problems)
	}
	if method := strings.ToUpper(strings.TrimSpace(t.Method)); method != "" && method != "GET" && method != "POST" {
		*problems = append(*problems, fmt.Sprintf("%s: method must be GET or POST, got %q", prefix, t.Method))
	}
}

func validateURL(prefix, raw string, allowDomains []string, problems *[]string) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Hostname() == "" {
		*problems = append(*problems, prefix+": url must be an absolute http(s) URL")
		return
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		*problems = append(*problems, fmt.Sprintf("%s: url scheme must be http or https, got %q", prefix, u.Scheme))
		return
	}
	if len(allowDomains) > 0 && !netguard.HostAllowed(u.Hostname(), allowDomains) {
		*problems = append(*problems, fmt.Sprintf("%s: url host %q is not covered by allowDomains", prefix, u.Hostname()))
	}
}

func isJSONObject(raw []byte) bool {
	var m map[string]any
	return strings.HasPrefix(strings.TrimSpace(string(raw)), "{") && json.Unmarshal(raw, &m) == nil
}

func sortedKeys(m map[string]ProviderConfig) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
