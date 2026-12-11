// Package cliui implements the small interactive terminal layer used by
// `createcode chat`: raw-mode line editing, history, pickers and styling.
package cliui

import (
	"os"
	"strings"

	"golang.org/x/term"
)

// Terminal wraps stdin/stdout and owns the raw-mode state.
type Terminal struct {
	In     *os.File
	Out    *os.File
	Err    *os.File
	state  *term.State
	raw    bool
	theme  *Theme
	closed bool
}

// New returns a terminal using in for input and out for rendered output.
func New(in, out, errOut *os.File) *Terminal {
	t := &Terminal{In: in, Out: out, Err: errOut}
	// The console screen buffer owns the VT mode; enable it through stdout and
	// stderr so either stream renders ANSI correctly.
	enableVirtualTerminal(os.Stdout)
	enableVirtualTerminal(os.Stderr)
	enableVirtualTerminal(out)
	enableVirtualTerminal(errOut)
	t.theme = NewTheme(t.ColorEnabled())
	return t
}

// IsTTY reports whether f is an interactive terminal.
func IsTTY(f *os.File) bool {
	return f != nil && term.IsTerminal(int(f.Fd()))
}

// Interactive reports whether the editor path should be used.
func (t *Terminal) Interactive() bool {
	return t != nil && IsTTY(t.In)
}

// EnterRaw switches the terminal to raw mode.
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

// LeaveRaw restores the terminal mode saved by EnterRaw.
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

// Close restores the terminal and releases the editor state.
func (t *Terminal) Close() {
	if t == nil || t.closed {
		return
	}
	t.LeaveRaw()
	t.closed = true
}

// Width returns the usable terminal width (defaults to 80).
func (t *Terminal) Width() int {
	if t == nil || t.Out == nil {
		return 80
	}
	if w, _, err := term.GetSize(int(t.Out.Fd())); err == nil && w > 0 {
		return w
	}
	return 80
}

// Theme returns the styling helper for this terminal.
func (t *Terminal) Theme() *Theme {
	if t == nil {
		return &Theme{}
	}
	return t.theme
}

// ColorEnabled reports whether ANSI color should be emitted.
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
