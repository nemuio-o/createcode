//go:build unix

package session

import (
	"errors"

	"golang.org/x/sys/unix"
)

func diskSpaceForPath(path string) (*DiskVolume, error) {
	var stat unix.Statfs_t
	if err := unix.Statfs(path, &stat); err != nil {
		return nil, err
	}
	if stat.Bsize <= 0 {
		return nil, errors.New("invalid filesystem block size")
	}
	blockSize := uint64(stat.Bsize)
	total, ok := checkedBlockBytes(uint64(stat.Blocks), blockSize)
	if !ok {
		return nil, errors.New("filesystem capacity overflow")
	}
	free, ok := checkedBlockBytes(uint64(stat.Bfree), blockSize)
	if !ok {
		return nil, errors.New("filesystem free space overflow")
	}
	available, ok := checkedBlockBytes(uint64(stat.Bavail), blockSize)
	if !ok {
		return nil, errors.New("filesystem available space overflow")
	}
	return validDiskVolume(total, free, available)
}
