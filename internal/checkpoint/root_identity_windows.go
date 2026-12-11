//go:build windows

package checkpoint

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	"golang.org/x/sys/windows"
)

func resolveWorkspaceRoot(root string) (resolvedPath, identity string, err error) {
	root = strings.TrimSpace(root)
	if root == "" {
		return "", "", errors.New("workspace root is empty")
	}
	absolute, err := filepath.Abs(filepath.FromSlash(root))
	if err != nil {
		return "", "", err
	}
	name, err := windows.UTF16PtrFromString(absolute)
	if err != nil {
		return "", "", err
	}
	handle, err := windows.CreateFile(
		name,
		windows.FILE_READ_ATTRIBUTES,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE,
		nil,
		windows.OPEN_EXISTING,
		windows.FILE_FLAG_BACKUP_SEMANTICS,
		0,
	)
	if err != nil {
		return "", "", fmt.Errorf("open workspace root: %w", err)
	}
	defer windows.CloseHandle(handle)

	buffer := make([]uint16, 32768)
	n, err := windows.GetFinalPathNameByHandle(handle, &buffer[0], uint32(len(buffer)), 0)
	if err != nil {
		return "", "", fmt.Errorf("resolve workspace root: %w", err)
	}
	if n == 0 || n >= uint32(len(buffer)) {
		return "", "", errors.New("resolved workspace path exceeds the Windows path limit")
	}
	resolvedPath = windows.UTF16ToString(buffer[:n])
	if strings.HasPrefix(resolvedPath, `\\?\UNC\`) {
		resolvedPath = `\\` + strings.TrimPrefix(resolvedPath, `\\?\UNC\`)
	} else {
		resolvedPath = strings.TrimPrefix(resolvedPath, `\\?\`)
	}
	resolvedPath = filepath.Clean(resolvedPath)

	var info windows.ByHandleFileInformation
	if err := windows.GetFileInformationByHandle(handle, &info); err != nil {
		return "", "", fmt.Errorf("identify workspace root: %w", err)
	}
	identity = fmt.Sprintf("%s|%08x:%08x%08x", resolvedPath, info.VolumeSerialNumber, info.FileIndexHigh, info.FileIndexLow)
	return resolvedPath, identity, nil
}
