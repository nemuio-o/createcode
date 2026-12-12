package main

import (
	"errors"

	"github.com/nemuio-o/createcode/internal/workspacetrust"
)

func devserverStartAllowed(cwd string, allowUntrusted bool) error {
	if allowUntrusted || workspacetrust.IsTrusted(cwd) {
		return nil
	}
	return errors.New("refusing to start the dev server: the folder is not trusted")
}
