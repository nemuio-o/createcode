//go:build !windows

package searxng

import "os/exec"

func hideWindow(*exec.Cmd) {}
