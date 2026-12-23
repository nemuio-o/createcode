package server

import (
	"context"
	"errors"
	"log"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/nemuio-o/createcode/internal/workspacetrust"
)

func TemporaryWorkspaceRoot() string {
	configDir, err := os.UserConfigDir()
	if err != nil || configDir == "" {
		return ""
	}
	return filepath.Join(configDir, "CreateCode", "workspaces")
}

func validTemporaryWorkspaceID(sessionID string) bool {
	if len(sessionID) != 20 || !strings.HasPrefix(sessionID, "ses_") {
		return false
	}
	for _, r := range sessionID[4:] {
		if !(r >= '0' && r <= '9' || r >= 'a' && r <= 'f') {
			return false
		}
	}
	return true
}

func ensureTemporaryWorkspace(root, sessionID string) error {
	if !validTemporaryWorkspaceID(sessionID) {
		return errors.New("invalid temporary workspace identity")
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

func trustTemporaryWorkspaceRoot(root string) error {
	d := workspacetrust.Check(root)
	if d.Error != "" || d.Source != "" {
		return nil
	}
	return workspacetrust.Set(root, true)
}

func removeTemporaryWorkspace(root, sessionID string) error {
	if !validTemporaryWorkspaceID(sessionID) {
		return errors.New("invalid temporary workspace identity")
	}
	if strings.TrimSpace(root) == "" {
		return errors.New("invalid temporary workspace root")
	}
	root, err := filepath.Abs(root)
	if err != nil {
		return err
	}
	rootInfo, err := os.Lstat(root)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if !rootInfo.IsDir() || rootInfo.Mode()&os.ModeSymlink != 0 {
		return errors.New("temporary workspace root is not a private directory")
	}
	workspace := filepath.Join(root, sessionID)
	relative, err := filepath.Rel(root, workspace)
	if err != nil || relative != sessionID {
		return errors.New("temporary workspace escaped its managed root")
	}
	info, err := os.Lstat(workspace)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return errors.New("temporary workspace path is not a private directory")
	}
	resolvedRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		return err
	}
	resolvedWorkspace, err := filepath.EvalSymlinks(workspace)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if resolvedWorkspace != filepath.Join(resolvedRoot, sessionID) {
		return errors.New("temporary workspace escaped its managed root")
	}
	return os.RemoveAll(workspace)
}

func RemoveTemporaryWorkspace(root, sessionID string) error {
	return removeTemporaryWorkspace(root, sessionID)
}

// orphanWorkspaceMinAge keeps the sweep away from folders that a delete is removing right now.
const orphanWorkspaceMinAge = time.Hour

// OrphanTemporaryWorkspaceFolders lists the managed folders of deleted threads. A folder that no
// deleted thread is known for stays: it can belong to a thread in another database.
func OrphanTemporaryWorkspaceFolders(root string, deleted map[string]bool) ([]string, error) {
	if strings.TrimSpace(root) == "" {
		return nil, nil
	}
	root, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	rootInfo, err := os.Lstat(root)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if !rootInfo.IsDir() || rootInfo.Mode()&os.ModeSymlink != 0 {
		return nil, errors.New("temporary workspace root is not a private directory")
	}
	resolvedRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, entry := range entries {
		name := entry.Name()
		if !deleted[name] || !validTemporaryWorkspaceID(name) {
			continue
		}
		info, err := os.Lstat(filepath.Join(root, name))
		if err != nil {
			continue
		}
		if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			continue
		}
		resolved, err := filepath.EvalSymlinks(filepath.Join(root, name))
		if err != nil || resolved != filepath.Join(resolvedRoot, name) {
			continue
		}
		if time.Since(info.ModTime()) >= orphanWorkspaceMinAge {
			out = append(out, name)
		}
	}
	return out, nil
}

func (s *server) closeSessionTerminals(sessionID string) {
	if s.terminals == nil || sessionID == "" {
		return
	}
	for _, item := range s.terminals.List("", sessionID) {
		if err := s.terminals.Stop(item.ID); err != nil {
			log.Printf("warning: terminal stop for session %s: %v", sessionID, err)
		}
	}
}

func (s *server) removeTemporaryWorkspaces(sessionIDs []string) {
	if s.tempWorkspaceRoot == "" || len(sessionIDs) == 0 {
		return
	}
	for _, sessionID := range sessionIDs {
		if err := removeTemporaryWorkspace(s.tempWorkspaceRoot, sessionID); err != nil {
			log.Printf("warning: temporary workspace cleanup failed for %s: %v", sessionID, err)
			continue
		}
		if err := s.st.ForgetDeletedTemporaryWorkspace(context.Background(), sessionID); err != nil {
			log.Printf("warning: temporary workspace record for %s: %v", sessionID, err)
		}
	}
}

// removePurgedTemporaryWorkspaces cleans up after a purge. listed was read before the purge, which
// keeps a thread that a stopped run has just written to: that thread keeps its folder.
func (s *server) removePurgedTemporaryWorkspaces(ctx context.Context, listed []string) {
	deleted, err := s.st.DeletedSessionIDs(context.WithoutCancel(ctx), listed)
	if err != nil {
		log.Printf("warning: temporary workspace cleanup skipped: %v", err)
		return
	}
	for _, sessionID := range deleted {
		s.closeSessionTerminals(sessionID)
	}
	s.removeTemporaryWorkspaces(deleted)
}
