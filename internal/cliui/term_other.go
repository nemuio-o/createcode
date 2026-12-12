//go:build !windows

package cliui

import "os"

func enableVirtualTerminal(*os.File) {}
