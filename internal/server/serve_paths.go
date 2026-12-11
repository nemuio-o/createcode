package server

import (
	"context"
	"os"
	"path/filepath"
	"strings"
)

// workspaceFile resolves rel inside root and requires the target to exist,
// rejecting absolute paths, "..", and symlink escapes.
func workspaceFile(root, rel string) (string, bool) {
	resolved, ok := safeWorkspacePath(root, rel, true)
	if !ok {
		return "", false
	}
	info, err := os.Stat(resolved)
	if err != nil || info.IsDir() {
		return "", false
	}
	return resolved, true
}

// resolveEditorTarget resolves raw against the allowed roots. A relative path
// is tried under each root in order; an absolute path must already sit inside
// one of them. The returned path is the symlink-resolved absolute file or
// directory.
func resolveEditorTarget(raw string, roots []string) (string, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", false
	}
	if filepath.IsAbs(raw) {
		candidate, err := filepath.Abs(raw)
		if err != nil {
			return "", false
		}
		if resolved, err := filepath.EvalSymlinks(candidate); err == nil {
			candidate = resolved
		}
		for _, root := range roots {
			if root == "" {
				continue
			}
			realRoot, err := filepath.EvalSymlinks(root)
			if err != nil {
				continue
			}
			if pathWithin(realRoot, candidate) {
				if info, err := os.Stat(candidate); err == nil && (info.Mode().IsRegular() || info.IsDir()) {
					return candidate, true
				}
			}
		}
		return "", false
	}
	if hasParentTraversal(raw) {
		return "", false
	}
	for _, root := range roots {
		if root == "" {
			continue
		}
		if resolved, ok := safeWorkspacePath(root, raw, true); ok {
			if info, err := os.Stat(resolved); err == nil && (info.Mode().IsRegular() || info.IsDir()) {
				return resolved, true
			}
		}
	}
	return "", false
}

// hasParentTraversal reports whether any component of a slash or backslash path
// is "..", checked before filepath.Clean would remove it.
func hasParentTraversal(p string) bool {
	for _, seg := range strings.FieldsFunc(filepath.ToSlash(p), func(r rune) bool { return r == '/' }) {
		if seg == ".." {
			return true
		}
	}
	return false
}

// homeDir returns the user's home folder, or "" when it cannot be resolved.
func homeDir() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Clean(home)
}

// withinHome reports whether target (after resolving symlinks) is the user's
// home folder or sits under it.
func withinHome(target string) bool {
	home := homeDir()
	if home == "" {
		return false
	}
	realHome, err := filepath.EvalSymlinks(home)
	if err != nil {
		return false
	}
	realTarget, err := filepath.EvalSymlinks(target)
	if err != nil {
		return false
	}
	return pathWithin(realHome, realTarget)
}

// projectRoots returns the session workspace followed by every registered
// project path, in order and without duplicates.
func (s *server) projectRoots(cwd string) []string {
	roots := make([]string, 0, 8)
	seen := map[string]bool{}
	add := func(p string) {
		p = strings.TrimSpace(p)
		if p == "" {
			return
		}
		abs, err := filepath.Abs(p)
		if err != nil {
			return
		}
		if seen[abs] {
			return
		}
		seen[abs] = true
		roots = append(roots, abs)
	}
	add(cwd)
	if s.st != nil {
		if projects, err := s.st.ListProjects(context.Background()); err == nil {
			for _, project := range projects {
				add(project.Path)
			}
		}
	}
	return roots
}
