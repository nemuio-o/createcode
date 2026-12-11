package config

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// ExternalDirectoryKey is the config key holding the folders outside the
// workspace that tools may read and write.
const ExternalDirectoryKey = "permissions.external_directory"

// ExternalDirectoriesInFile returns the unscoped external-directory allowlist
// stored in one config file (no profile keys, no merging with other files).
func ExternalDirectoriesInFile(path string) []string {
	if path == "" {
		return nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	data = bytes.TrimPrefix(data, []byte("\xef\xbb\xbf"))
	var out []string
	for _, line := range strings.Split(string(data), "\n") {
		k, v, ok := cutConfigLine(line)
		if !ok || k != ExternalDirectoryKey {
			continue
		}
		out = append(out, splitExternalList(v)...)
	}
	return out
}

// NormalizeExternalDirectories validates folders before they are saved as the
// user-level allowlist: each must be an absolute path to an existing folder and
// must not be a filesystem root. Duplicates (case-insensitive on Windows) are
// dropped; order is kept.
func NormalizeExternalDirectories(dirs []string) ([]string, error) {
	out := make([]string, 0, len(dirs))
	seen := map[string]bool{}
	for _, raw := range dirs {
		dir := strings.TrimSpace(raw)
		if dir == "" {
			continue
		}
		if strings.ContainsAny(dir, "\r\n") {
			return nil, errors.New("folder paths must not contain line breaks")
		}
		if !filepath.IsAbs(dir) {
			return nil, fmt.Errorf("%s is not an absolute path", dir)
		}
		dir = filepath.Clean(dir)
		if isFilesystemRoot(dir) {
			return nil, fmt.Errorf("%s is a drive or filesystem root; choose a narrower folder", dir)
		}
		info, err := os.Stat(dir)
		if err != nil {
			return nil, fmt.Errorf("%s does not exist", dir)
		}
		if !info.IsDir() {
			return nil, fmt.Errorf("%s is not a folder", dir)
		}
		key := dir
		if os.PathSeparator == '\\' {
			key = strings.ToLower(dir)
		}
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, dir)
	}
	return out, nil
}

// SetUserExternalDirectories replaces the user-level allowlist. An empty list
// removes the key.
func SetUserExternalDirectories(dirs []string) error {
	if len(dirs) == 0 {
		return UnsetUserConfig(ExternalDirectoryKey)
	}
	value, err := json.Marshal(dirs)
	if err != nil {
		return err
	}
	return SetUserConfig(ExternalDirectoryKey, string(value))
}

func isFilesystemRoot(dir string) bool {
	return filepath.Dir(dir) == dir
}
