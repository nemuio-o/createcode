//go:build windows

package bgjob

import (
	"fmt"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
)

const (
	createNewProcessGroup = 0x00000200
	createNoWindow        = 0x08000000
)

// detachAttr starts the child in its own process group without a console so it
// survives the parent's turn, while taskkill can still find the tree by PID.
func detachAttr() *syscall.SysProcAttr {
	return &syscall.SysProcAttr{
		CreationFlags: createNewProcessGroup | createNoWindow,
		HideWindow:    true,
	}
}

func killTree(pid int) error {
	if pid <= 0 {
		return nil
	}
	out, err := exec.Command("taskkill", "/PID", strconv.Itoa(pid), "/T", "/F").CombinedOutput()
	if err == nil || !pidAlive(pid) {
		return nil
	}
	return fmt.Errorf("taskkill %d: %v: %s", pid, err, strings.TrimSpace(string(out)))
}
