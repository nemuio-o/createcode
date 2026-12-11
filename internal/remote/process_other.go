//go:build !windows && !unix

package remote

import "os/exec"

func prepareProcess(*exec.Cmd) {}

func killProcessTree(cmd *exec.Cmd) {
	if cmd.Process != nil {
		_ = cmd.Process.Kill()
	}
}
