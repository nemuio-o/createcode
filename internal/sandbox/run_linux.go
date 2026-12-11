//go:build linux

package sandbox

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"syscall"
	"time"
)

func runPlatform(ctx context.Context, profile Profile, argv []string, cwd, _ string) (res Result, err error) {
	if profile.RequireAppContainer {
		return res, fmt.Errorf("%w: AppContainer is only supported on Windows", ErrUnsupported)
	}
	started := time.Now()
	defer func() { res.Duration = time.Since(started) }()

	outRead, outWrite, err := os.Pipe()
	if err != nil {
		return res, fmt.Errorf("sandbox: create stdout capture: %w", err)
	}
	errRead, errWrite, err := os.Pipe()
	if err != nil {
		outRead.Close()
		outWrite.Close()
		return res, fmt.Errorf("sandbox: create stderr capture: %w", err)
	}
	outCap := startCapture(outRead)
	errCap := startCapture(errRead)
	writeEnds := []*os.File{outWrite, errWrite}
	closeWriteEnds := func() {
		for i, f := range writeEnds {
			if f != nil {
				_ = f.Close()
				writeEnds[i] = nil
			}
		}
	}
	defer closeWriteEnds()

	env := BuildEnv(profile.EnvAllowlist)
	env = applyExtraEnv(env, profile.ExtraEnv)
	var cmd *exec.Cmd
	if limitEnv, wrapped := linuxLimitSetup(profile); wrapped {
		env = append(env, limitEnv...)
		shellArgs := append([]string{"-c", linuxLimitScript, "createcode-sandbox"}, argv...)
		cmd = exec.Command("/bin/sh", shellArgs...)
	} else {
		cmd = exec.Command(argv[0], argv[1:]...)
	}
	cmd.Dir = cwd
	cmd.Env = env
	cmd.Stdout = outWrite
	cmd.Stderr = errWrite
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true, Pdeathsig: syscall.SIGKILL}

	if err := cmd.Start(); err != nil {
		return res, fmt.Errorf("sandbox: start %q: %w", argv[0], err)
	}
	closeWriteEnds()

	waitCh := make(chan error, 1)
	go func() { waitCh <- cmd.Wait() }()

	select {
	case waitErr := <-waitCh:
		if waitErr != nil {
			var exitErr *exec.ExitError
			if errors.As(waitErr, &exitErr) {
				res.ExitCode = exitErr.ExitCode()
			} else {
				return res, fmt.Errorf("sandbox: wait: %w", waitErr)
			}
		}
	case <-ctx.Done():
		if cmd.Process != nil {
			_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		}
		<-waitCh
		captureErr := fillCaptures(&res, outCap, errCap)
		return res, errors.Join(ctx.Err(), captureErr)
	}

	captureErr := fillCaptures(&res, outCap, errCap)
	if captureErr != nil {
		return res, fmt.Errorf("sandbox: read captured output: %w", captureErr)
	}
	return res, nil
}
