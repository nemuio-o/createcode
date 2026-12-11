package main

import (
	"errors"

	"github.com/nemuio-o/createcode/internal/workspacetrust"
)

// devserverStartAllowed reports whether the CLI may start the detected dev
// server. A dev server runs repository code, so an untrusted folder is refused
// unless the operator passes --allow-untrusted.
func devserverStartAllowed(cwd string, allowUntrusted bool) error {
	if allowUntrusted || workspacetrust.IsTrusted(cwd) {
		return nil
	}
	return errors.New("refusing to start the dev server: the folder is not trusted")
}
