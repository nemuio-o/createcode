//go:build unix

package remote

import (
	"os/exec"
	"syscall"
)

// prepareProcess puts the child in its own process group so cancellation can
// target the whole tree without signalling the parent's group.
func prepareProcess(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
}

func killProcessTree(cmd *exec.Cmd) {
	if cmd.Process == nil {
		return
	}
	_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	_ = cmd.Process.Kill()
}
