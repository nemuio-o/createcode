package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/nemuio-o/createcode/internal/config"
	"github.com/nemuio-o/createcode/internal/supportbundle"
)

type supportFile = supportbundle.File

func supportBundleCmd(args []string) error {
	cwd, _ := os.Getwd()
	out := cwd
	jsonOut := false
	for i := 0; i < len(args); i++ {
		switch {
		case args[i] == "--cwd":
			if i+1 >= len(args) {
				return fmt.Errorf("--cwd requires a value")
			}
			i++
			cwd = args[i]
		case strings.HasPrefix(args[i], "--cwd="):
			cwd = strings.TrimPrefix(args[i], "--cwd=")
		case args[i] == "--out":
			if i+1 >= len(args) {
				return fmt.Errorf("--out requires a value")
			}
			i++
			out = args[i]
		case strings.HasPrefix(args[i], "--out="):
			out = strings.TrimPrefix(args[i], "--out=")
		case args[i] == "--json":
			jsonOut = true
		default:
			return fmt.Errorf("usage: createcode support-bundle [--cwd DIR] [--out DIR] [--json]")
		}
	}
	if strings.TrimSpace(cwd) == "" {
		return fmt.Errorf("--cwd requires a value")
	}
	if strings.TrimSpace(out) == "" {
		return fmt.Errorf("--out requires a value")
	}
	files, err := collectSupport(cwd)
	if err != nil {
		return err
	}
	ts := time.Now().Format("20060102-150405")
	dir := filepath.Join(out, "createcode-support-"+ts)
	for i := 1; ; i++ {
		if _, err := os.Stat(dir); os.IsNotExist(err) {
			break
		}
		dir = filepath.Join(out, fmt.Sprintf("createcode-support-%s-%d", ts, i))
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	names := make([]string, 0, len(files))
	for _, f := range files {
		if err := os.WriteFile(filepath.Join(dir, f.Name), []byte(f.Content), 0o644); err != nil {
			return err
		}
		names = append(names, f.Name)
	}
	if jsonOut {
		b, err := json.MarshalIndent(map[string]any{"dir": dir, "files": names}, "", "  ")
		if err != nil {
			return err
		}
		fmt.Println(string(b))
		return nil
	}
	fmt.Println(dir)
	return nil
}

// collectSupport builds the redacted diagnostic bundle (shared with the
// server's GET /api/v1/support handler).
func collectSupport(cwd string) ([]supportFile, error) {
	return supportbundle.Collect(cwd)
}

// configKeyPool returns the resolved multi-key pool, falling back to APIKey for
// callers that construct Config directly.
func configKeyPool(cfg config.Config) []string {
	if len(cfg.APIKeys) > 0 {
		return cfg.APIKeys
	}
	if strings.TrimSpace(cfg.APIKey) != "" {
		return []string{cfg.APIKey}
	}
	return nil
}
