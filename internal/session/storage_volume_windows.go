//go:build windows

package session

import "golang.org/x/sys/windows"

func diskSpaceForPath(path string) (*DiskVolume, error) {
	directory, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return nil, err
	}
	var available, total, free uint64
	if err := windows.GetDiskFreeSpaceEx(directory, &available, &total, &free); err != nil {
		return nil, err
	}
	return validDiskVolume(total, free, available)
}
