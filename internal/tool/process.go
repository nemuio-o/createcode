package tool

import (
	"errors"
	"fmt"
	"os/exec"
)

// ShellProcessError identifies the safe, fixed stage where a shell process
// could not be prepared or started. Err remains available to callers that
// need local diagnostics; server logs should report Stage and a numeric OS
// error code instead of the raw text, which can contain paths.
type ShellProcessError struct {
	Stage string
	Err   error
}

func (e *ShellProcessError) Error() string {
	if e == nil {
		return "shell process failed"
	}
	if e.Err == nil {
		return "shell process failed at " + e.Stage
	}
	return fmt.Sprintf("shell process failed at %s: %v", e.Stage, e.Err)
}

func (e *ShellProcessError) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Err
}

func shellProcessFailure(stage string, err error) error {
	if err == nil {
		return nil
	}
	var existing *ShellProcessError
	if errors.As(err, &existing) {
		return err
	}
	return &ShellProcessError{Stage: stage, Err: err}
}

// shellProcessTree keeps the shell and descendants inside one lifecycle so a
// timeout cannot return from the shell while orphaned children retain output
// handles or continue running.
type shellProcessTree interface {
	prepare(*exec.Cmd) error
	start(*exec.Cmd) error
	kill(*exec.Cmd)
	close()
}

func newShellProcessTree() shellProcessTree { return newPlatformShellProcessTree() }
