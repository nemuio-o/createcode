//go:build !windows

package tool

import "errors"

func platformDesktopBackend([]string) (desktopBackend, error) {
	return nil, errors.New("the desktop tool is not supported on this operating system (Windows only)")
}
