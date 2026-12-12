//go:build !windows

package terminal

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/aymanbagabas/go-pty"
)

type filterState struct{}

type treeState struct{}

func shellCommand(p pty.Pty, _ string) *pty.Cmd {
	shell := "/bin/sh"
	if candidate := os.Getenv("SHELL"); filepath.IsAbs(candidate) {
		if info, err := os.Stat(candidate); err == nil && info.Mode().IsRegular() && info.Mode().Perm()&0o111 != 0 {
			shell = candidate
		}
	}
	cmd := p.Command(shell)
	cmd.Env = withTerm(os.Environ(), "xterm-256color")
	return cmd
}

func withTerm(env []string, term string) []string {
	result := make([]string, 0, len(env)+1)
	for _, entry := range env {
		if strings.HasPrefix(entry, "TERM=") {
			continue
		}
		result = append(result, entry)
	}
	return append(result, "TERM="+term)
}

func (p *ptyProcess) setup() error {
	if unixPty, ok := p.pty.(pty.UnixPty); ok {
		_ = unixPty.Slave().Close()
	}
	return nil
}

func (p *ptyProcess) terminateTree() error {
	if p.reaped.Load() || p.cmd.Process == nil {
		return nil
	}
	pgid := p.cmd.Process.Pid
	var result error
	if err := syscall.Kill(-pgid, syscall.SIGHUP); !groupGone(err) {
		result = err
	}
	if err := syscall.Kill(-pgid, syscall.SIGKILL); !groupGone(err) {
		result = errors.Join(result, err)
	}
	return result
}

func groupGone(err error) bool {
	return err == nil || errors.Is(err, syscall.ESRCH) || errors.Is(err, syscall.EPERM)
}

func (p *ptyProcess) closePty() error {
	err := p.pty.Close()
	if errors.Is(err, os.ErrClosed) {
		return nil
	}
	return err
}

func (p *ptyProcess) Read(buffer []byte) (int, error) {
	return p.pty.Read(buffer)
}

func (p *ptyProcess) Write(buffer []byte) (int, error) {
	return p.pty.Write(buffer)
}

func promptReady(string) bool { return true }
