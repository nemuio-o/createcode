//go:build unix

package tool

import (
	"os/exec"
	"syscall"
)

type unixShellProcessTree struct{}

func newPlatformShellProcessTree() shellProcessTree { return unixShellProcessTree{} }

func (unixShellProcessTree) prepare(cmd *exec.Cmd) error {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	return nil
}

func (unixShellProcessTree) start(cmd *exec.Cmd) error { return cmd.Start() }

func (unixShellProcessTree) kill(cmd *exec.Cmd) {
	if cmd.Process == nil {
		return
	}
	_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	_ = cmd.Process.Kill()
}

func (unixShellProcessTree) close() {}
