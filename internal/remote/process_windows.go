//go:build windows

package remote

import (
	"os/exec"
	"strconv"
	"syscall"
)

func prepareProcess(*exec.Cmd) {}

// killProcessTree terminates only the child started by this runner and its
// descendants. taskkill's /T flag walks the child's own tree; the direct Kill is
// a fallback when taskkill is unavailable.
func killProcessTree(cmd *exec.Cmd) {
	if cmd.Process == nil {
		return
	}
	kill := exec.Command("taskkill.exe", "/PID", strconv.Itoa(cmd.Process.Pid), "/T", "/F")
	kill.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	_ = kill.Run()
	_ = cmd.Process.Kill()
}
