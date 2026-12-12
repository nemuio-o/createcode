//go:build !unix && !windows

package tool

import (
	"os/exec"
)

type directShellProcess struct{}

func newPlatformShellProcessTree() shellProcessTree { return directShellProcess{} }

func (directShellProcess) prepare(*exec.Cmd) error { return nil }

func (directShellProcess) start(cmd *exec.Cmd) error { return cmd.Start() }

func (directShellProcess) kill(cmd *exec.Cmd) {
	if cmd.Process != nil {
		_ = cmd.Process.Kill()
	}
}

func (directShellProcess) close() {}
