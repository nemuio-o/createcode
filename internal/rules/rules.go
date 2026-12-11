// Package rules loads per-file/glob project rules from
// <root>/.createcode/rules.json and resolves them for a given path.
package rules

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"

	"github.com/nemuio-o/createcode/internal/approval"
)

// Rule is one path-glob to instruction mapping.
type Rule struct {
	Glob string `json:"glob"`
	Text string `json:"text"`
}

// Config is the parsed .createcode/rules.json.
type Config struct {
	Rules []Rule `json:"rules"`
}

// Load reads <root>/.createcode/rules.json (missing/invalid => empty).
func Load(root string) Config {
	data, err := os.ReadFile(filepath.Join(root, ".createcode", "rules.json"))
	if err != nil {
		return Config{}
	}
	var cfg Config
	if json.Unmarshal(data, &cfg) != nil {
		return Config{}
	}
	return cfg
}

// For returns the rules whose glob matches path, in configuration order.
func For(cfg Config, path string) []Rule {
	path = filepath.ToSlash(strings.TrimSpace(path))
	if path == "" {
		return nil
	}
	var out []Rule
	for _, r := range cfg.Rules {
		if approval.MatchPath(r.Glob, path) {
			out = append(out, r)
		}
	}
	return out
}
