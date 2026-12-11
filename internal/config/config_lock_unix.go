//go:build !windows

package config

import (
	"os"
	"path/filepath"
	"syscall"
)

func lockUserConfigFile(configPath string) (func(), error) {
	return lockFileExclusive(filepath.Join(filepath.Dir(configPath), ".createcode-config.lock"))
}

// lockFileExclusive takes a blocking cross-process exclusive lock on lockPath.
func lockFileExclusive(lockPath string) (func(), error) {
	file, err := os.OpenFile(lockPath, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(file.Fd()), syscall.LOCK_EX); err != nil {
		_ = file.Close()
		return nil, err
	}
	return func() {
		_ = syscall.Flock(int(file.Fd()), syscall.LOCK_UN)
		_ = file.Close()
	}, nil
}
