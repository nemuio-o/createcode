// Package plugin loads command-backed tool definitions from
// <workspace>/.createcode/plugins.json.
package plugin

import (
	"encoding/json"
	"os"
	"path/filepath"

	"github.com/nemuio-o/createcode/internal/workspacetrust"
)

type ToolDef struct {
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Command     string   `json:"command"`
	Args        []string `json:"args"`
}

type Config struct {
	Tools []ToolDef `json:"tools"`
}

// Load reads <root>/.createcode/plugins.json (missing/invalid => empty).
func Load(root string) Config {
	data, err := os.ReadFile(filepath.Join(root, ".createcode", "plugins.json"))
	if err != nil {
		return Config{}
	}
	var cfg Config
	if json.Unmarshal(data, &cfg) != nil {
		return Config{}
	}
	return cfg
}

// LoadForRun returns the plugin tool definitions that may run for root. An
// untrusted folder contributes none: its tools stay visible through Load, but
// they are never registered for a run (Restricted Mode).
func LoadForRun(root string) Config {
	if !workspacetrust.IsTrusted(root) {
		return Config{}
	}
	return Load(root)
}
