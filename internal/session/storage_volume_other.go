//go:build !windows && !unix

package session

import "errors"

func diskSpaceForPath(string) (*DiskVolume, error) {
	return nil, errors.New("filesystem capacity measurement is unsupported on this platform")
}
