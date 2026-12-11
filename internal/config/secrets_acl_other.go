//go:build !windows

package config

import "os"

// secureSecretsFile restricts a credential file to its owner.
func secureSecretsFile(path string) error {
	return os.Chmod(path, 0o600)
}

// syncDir flushes a directory entry after a rename (best effort).
func syncDir(dir string) {
	if d, err := os.Open(dir); err == nil {
		_ = d.Sync()
		_ = d.Close()
	}
}

// replaceFile atomically renames src over dst.
func replaceFile(src, dst string) error { return os.Rename(src, dst) }
