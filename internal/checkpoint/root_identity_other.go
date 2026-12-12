//go:build !windows

package checkpoint

import (
	"fmt"
	"path/filepath"
	"strings"
)

func resolveWorkspaceRoot(root string) (resolvedPath, identity string, err error) {
	root = strings.TrimSpace(root)
	if root == "" {
		return "", "", fmt.Errorf("workspace root is empty")
	}
	absolute, err := filepath.Abs(filepath.FromSlash(root))
	if err != nil {
		return "", "", err
	}
	resolvedPath, err = filepath.EvalSymlinks(absolute)
	if err != nil {
		return "", "", fmt.Errorf("resolve workspace root: %w", err)
	}
	resolvedPath = filepath.Clean(resolvedPath)
	return resolvedPath, resolvedPath, nil
}
