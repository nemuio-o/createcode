package terminal

import (
	"errors"
	"sync"
	"sync/atomic"

	"github.com/aymanbagabas/go-pty"
)

// ptyProcess wraps a go-pty pseudo-terminal and its command. Windows ConPTY
// and Unix PTYs share this implementation; the per-OS files provide the
// shell command, the read/write filters, and process-tree teardown.
type ptyProcess struct {
	mu     sync.Mutex
	pty    pty.Pty
	cmd    *pty.Cmd
	closed bool
	once   sync.Once
	filter filterState
	tree   treeState
	reaped atomic.Bool
}

func startProcess(cwd string, cols, rows int) (process, error) {
	p, err := pty.New()
	if err != nil {
		return nil, err
	}
	if err := p.Resize(cols, rows); err != nil {
		_ = p.Close()
		return nil, err
	}
	cmd := shellCommand(p, cwd)
	cmd.Dir = cwd
	if err := cmd.Start(); err != nil {
		_ = p.Close()
		return nil, err
	}
	proc := &ptyProcess{pty: p, cmd: cmd}
	if err := proc.setup(); err != nil {
		_ = proc.Close()
		return nil, err
	}
	return proc, nil
}

func (p *ptyProcess) Resize(cols, rows int) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.closed {
		return errors.New("terminal is closed")
	}
	return p.pty.Resize(cols, rows)
}

func (p *ptyProcess) Wait() (int, error) {
	err := p.cmd.Wait()
	p.reaped.Store(true)
	if p.cmd.ProcessState != nil {
		return p.cmd.ProcessState.ExitCode(), err
	}
	return -1, err
}

func (p *ptyProcess) Close() error {
	var err error
	p.once.Do(func() {
		p.mu.Lock()
		p.closed = true
		p.mu.Unlock()
		err = errors.Join(p.terminateTree(), p.closePty())
	})
	return err
}
