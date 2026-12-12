//go:build !windows

package config

import "os"

func secureSecretsFile(path string) error {
	return os.Chmod(path, 0o600)
}

func syncDir(dir string) {
	if d, err := os.Open(dir); err == nil {
		_ = d.Sync()
		_ = d.Close()
	}
}

func replaceFile(src, dst string) error { return os.Rename(src, dst) }
