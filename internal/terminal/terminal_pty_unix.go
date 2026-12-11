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

// shellCommand returns the user's shell attached to the pseudo-terminal. The
// shell is interactive because its stdin is a tty, so it needs no arguments.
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

// setup closes the parent's copy of the slave tty. Once the shell exits the
// master read then returns EOF/EIO instead of blocking.
func (p *ptyProcess) setup() error {
	if unixPty, ok := p.pty.(pty.UnixPty); ok {
		_ = unixPty.Slave().Close()
	}
	return nil
}

// terminateTree kills the shell's process group. go-pty starts the shell with
// Setsid, so its pid is also the process-group id. Skip signalling once Wait
// has reaped the process, which could otherwise target a recycled pgid.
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

// groupGone reports whether a kill of the shell's process group either
// succeeded or found nothing left to stop. ESRCH means the group is empty.
// macOS returns EPERM when every member has exited but the leader is not yet
// reaped (a zombie group). The pgid cannot be recycled while the leader is
// unreaped, so EPERM here cannot point at someone else's processes.
func groupGone(err error) bool {
	return err == nil || errors.Is(err, syscall.ESRCH) || errors.Is(err, syscall.EPERM)
}

// closePty ignores the "file already closed" error produced by the slave we
// closed in setup.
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

// promptReady is always true on Unix: the kernel line discipline buffers input
// sent before the shell is ready, so no prompt gate is needed.
func promptReady(string) bool { return true }
