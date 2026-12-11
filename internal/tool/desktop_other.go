//go:build !windows

package tool

// The desktop tool is Windows-only. On other systems the backend reports that
// it is unsupported, so the tool still parses its arguments and fails cleanly.

import "errors"

func platformDesktopBackend([]string) (desktopBackend, error) {
	return nil, errors.New("the desktop tool is not supported on this operating system (Windows only)")
}
