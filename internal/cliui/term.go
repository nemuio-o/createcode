package cliui

import (
	"os"
	"strings"

	"golang.org/x/term"
)

type Terminal struct {
	In     *os.File
	Out    *os.File
	Err    *os.File
	state  *term.State
	raw    bool
	theme  *Theme
	closed bool
}

func New(in, out, errOut *os.File) *Terminal {
	t := &Terminal{In: in, Out: out, Err: errOut}

	enableVirtualTerminal(os.Stdout)
	enableVirtualTerminal(os.Stderr)
	enableVirtualTerminal(out)
	enableVirtualTerminal(errOut)
	t.theme = NewTheme(t.ColorEnabled())
	return t
}

func IsTTY(f *os.File) bool {
	return f != nil && term.IsTerminal(int(f.Fd()))
}

func (t *Terminal) Interactive() bool {
	return t != nil && IsTTY(t.In)
}

func (t *Terminal) EnterRaw() error {
	if t == nil || t.raw || !t.Interactive() {
		return nil
	}
	state, err := term.MakeRaw(int(t.In.Fd()))
	if err != nil {
		return err
	}
	t.state = state
	t.raw = true
	return nil
}

func (t *Terminal) LeaveRaw() {
	if t == nil || !t.raw {
		return
	}
	if t.state != nil {
		_ = term.Restore(int(t.In.Fd()), t.state)
	}
	t.state = nil
	t.raw = false
}

func (t *Terminal) Close() {
	if t == nil || t.closed {
		return
	}
	t.LeaveRaw()
	t.closed = true
}

func (t *Terminal) Width() int {
	if t == nil || t.Out == nil {
		return 80
	}
	if w, _, err := term.GetSize(int(t.Out.Fd())); err == nil && w > 0 {
		return w
	}
	return 80
}

func (t *Terminal) Theme() *Theme {
	if t == nil {
		return &Theme{}
	}
	return t.theme
}

func (t *Terminal) ColorEnabled() bool {
	if t == nil || t.Out == nil || !IsTTY(t.Out) {
		return false
	}
	if strings.EqualFold(os.Getenv("TERM"), "dumb") {
		return false
	}
	if os.Getenv("NO_COLOR") != "" {
		return false
	}
	return true
}
