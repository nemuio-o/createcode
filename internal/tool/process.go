package tool

import (
	"errors"
	"fmt"
	"os/exec"
)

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

type shellProcessTree interface {
	prepare(*exec.Cmd) error
	start(*exec.Cmd) error
	kill(*exec.Cmd)
	close()
}

func newShellProcessTree() shellProcessTree { return newPlatformShellProcessTree() }
