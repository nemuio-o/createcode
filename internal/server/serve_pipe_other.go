//go:build !windows

package server

import (
	"errors"
	"net"
)

func validateCreateCodePipePath(string) error {
	return errors.New("--pipe is supported only on Windows")
}

func listenCreateCodePipe(string) (net.Listener, error) {
	return nil, errors.New("--pipe is supported only on Windows")
}
