package server

import (
	"errors"
	"os"
	"path/filepath"
	"strings"

	"github.com/nemuio-o/createcode/internal/workspacetrust"
)

func ensureTemporaryWorkspace(root, sessionID string) error {
	if len(sessionID) != 20 || !strings.HasPrefix(sessionID, "ses_") {
		return errors.New("invalid temporary workspace identity")
	}
	for _, r := range sessionID[4:] {
		if !(r >= '0' && r <= '9' || r >= 'a' && r <= 'f') {
			return errors.New("invalid temporary workspace identity")
		}
	}
	root, err := filepath.Abs(root)
	if err != nil || root == "" {
		return errors.New("invalid temporary workspace root")
	}
	if err := mkdirPathWithoutSymlinks(root); err != nil {
		return err
	}
	workspace := filepath.Join(root, sessionID)
	info, err := os.Lstat(workspace)
	if errors.Is(err, os.ErrNotExist) {
		err = os.Mkdir(workspace, 0o700)
		if errors.Is(err, os.ErrExist) {
			info, err = os.Lstat(workspace)
		} else if err == nil {
			info, err = os.Lstat(workspace)
		}
	}
	if err != nil {
		return err
	}
	if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return errors.New("temporary workspace path is not a private directory")
	}
	if err := restrictDirectoryPermissions(root); err != nil {
		return err
	}
	if err := restrictDirectoryPermissions(workspace); err != nil {
		return err
	}
	resolvedRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		return err
	}
	resolvedWorkspace, err := filepath.EvalSymlinks(workspace)
	if err != nil {
		return err
	}
	if resolvedWorkspace != filepath.Join(resolvedRoot, sessionID) {
		return errors.New("temporary workspace escaped its managed root")
	}
	return nil
}

func restrictDirectoryPermissions(path string) error {
	info, err := os.Stat(path)
	if err != nil {
		return err
	}
	if info.Mode().Perm()&0o077 == 0 {
		return nil
	}
	return os.Chmod(path, 0o700)
}

func mkdirPathWithoutSymlinks(path string) error {
	volume := filepath.VolumeName(path)
	current := volume + string(filepath.Separator)
	rest := strings.TrimPrefix(path, current)
	if volume != "" && !strings.HasPrefix(path, current) {
		current = volume
		rest = strings.TrimLeft(strings.TrimPrefix(path, volume), string(filepath.Separator))
	}
	for _, part := range strings.Split(rest, string(filepath.Separator)) {
		if part == "" || part == "." {
			continue
		}
		current = filepath.Join(current, part)
		info, err := os.Lstat(current)
		if errors.Is(err, os.ErrNotExist) {
			err = os.Mkdir(current, 0o700)
			if errors.Is(err, os.ErrExist) {
				info, err = os.Lstat(current)
			} else if err == nil {
				info, err = os.Lstat(current)
			}
		}
		if err != nil {
			return err
		}
		if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			return errors.New("temporary workspace root contains a non-directory or symbolic link")
		}
	}
	return nil
}

// trustTemporaryWorkspaceRoot trusts the folder that holds CreateCode's own
// private-section workspaces. CreateCode creates each one empty under the user
// config directory, so Restricted Mode there only hides the always-allow
// choice and nags on every private section. The user's own decision wins: if
// any recorded decision already covers the root (trusted or not, on the root
// or a parent), nothing is written.
func trustTemporaryWorkspaceRoot(root string) error {
	d := workspacetrust.Check(root)
	if d.Error != "" || d.Source != "" {
		return nil
	}
	return workspacetrust.Set(root, true)
}
