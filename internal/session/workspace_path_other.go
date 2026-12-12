//go:build !windows

package session

import "path/filepath"

func resolveExistingWorkspacePath(path string) (string, error) {
	return filepath.EvalSymlinks(path)
}
