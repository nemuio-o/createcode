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

func LoadForRun(root string) Config {
	if !workspacetrust.IsTrusted(root) {
		return Config{}
	}
	return Load(root)
}
