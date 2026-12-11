package plugin

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// marketStateFile stores the enabled ids of plugins installed under the plugins
// home. The same file is written by `createcode plugin enable|disable` in the
// plugin-market unit; the reader here only decides what DiscoverClaude loads.
const marketStateFile = "state.json"

// marketHomeEnv overrides the plugins home (default ~/.createcode/plugins).
const marketHomeEnv = "CREATECODE_PLUGIN_HOME"

type marketStateDoc struct {
	Enabled []string `json:"enabled"`
}

type marketInstall struct {
	dir     string
	id      string
	enabled bool
}

// marketInstalls lists the plugin directories under the plugins home. A
// missing home or state file means a fresh install with nothing enabled.
func marketInstalls() ([]marketInstall, error) {
	root, err := marketRoot()
	if err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	state, stateErr := readMarketState(root)
	enabled := make(map[string]bool, len(state.Enabled))
	for _, id := range state.Enabled {
		enabled[id] = true
	}
	out := make([]marketInstall, 0, len(entries))
	for _, e := range entries {
		name := e.Name()
		if !e.IsDir() || name == "catalog" || strings.HasPrefix(name, ".") {
			continue
		}
		out = append(out, marketInstall{dir: filepath.Join(root, name), id: name, enabled: enabled[name]})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].id < out[j].id })
	return out, stateErr
}

func marketRoot() (string, error) {
	if v := strings.TrimSpace(os.Getenv(marketHomeEnv)); v != "" {
		return filepath.Abs(v)
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".createcode", "plugins"), nil
}

func readMarketState(root string) (marketStateDoc, error) {
	data, err := os.ReadFile(filepath.Join(root, marketStateFile))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return marketStateDoc{}, nil
		}
		return marketStateDoc{}, err
	}
	var state marketStateDoc
	if err := json.Unmarshal(data, &state); err != nil {
		return marketStateDoc{}, fmt.Errorf("plugin state file is corrupt: %w", err)
	}
	return state, nil
}
