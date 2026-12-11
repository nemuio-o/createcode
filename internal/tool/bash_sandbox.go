package tool

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/nemuio-o/createcode/internal/sandbox"
)

// runSandboxedShell runs one bash command inside the OS sandbox. It never falls
// back to an unsandboxed run: a sandbox that cannot start produces an error
// result that tells the agent to retry with sandbox: false, which then goes
// through the approval gate.
func runSandboxedShell(ctx context.Context, ws *Workspace, command string, timeout time.Duration) (Result, error) {
	if !sandbox.ShellSupported() {
		return sandboxStartResult(command, fmt.Errorf("%w: %s", sandbox.ErrUnsupported, runtime.GOOS)), nil
	}
	systemRoot := os.Getenv("SystemRoot")
	if systemRoot == "" {
		systemRoot = os.Getenv("SYSTEMROOT")
	}
	if strings.TrimSpace(systemRoot) == "" {
		return sandboxStartResult(command, errors.New("Windows SystemRoot is unavailable")), nil
	}
	shell := filepath.Join(systemRoot, "System32", "cmd.exe")
	if info, err := os.Stat(shell); err != nil || !info.Mode().IsRegular() {
		return sandboxStartResult(command, fmt.Errorf("Windows command shell is unavailable: %s (%v)", shell, err)), nil
	}
	scratch := ws.ShellSandbox.ScratchDir
	extraEnv, err := sandboxShellEnv(ws, scratch)
	if err != nil {
		return sandboxStartResult(command, err), nil
	}
	// Protected paths (Git hooks and config, CI workflows, agent and editor
	// config, .env files) are restored after the run: the word check in
	// package risk is only a first filter (see bash_sandbox_protect.go).
	protection, err := snapshotShellProtection(ws.Root)
	if err != nil {
		return sandboxStartResult(command, err), nil
	}
	profile := sandbox.Profile{
		Name:                "agent-shell",
		RequireAppContainer: true,
		AllowWriteDirs:      []string{ws.Root, scratch},
		PinPaths:            protection.pins,
		EnvAllowlist:        SanitizedEnvNames(),
		ExtraEnv:            extraEnv,
		ExtraPathDirs:       filepath.SplitList(os.Getenv("PATH")),
		KillOnClose:         true,
	}
	runCtx, cancel := context.WithTimeoutCause(ctx, timeout, errBashTimeout)
	defer cancel()
	res, err := sandbox.RunWindowsShellAt(runCtx, profile, ws.Root, shell, command)
	if changed, kept := protection.restore(); len(changed) > 0 {
		res.ExitCode = nonZero(res.ExitCode)
		res.Stderr = strings.TrimLeft(res.Stderr+"\n"+protectedRestoredNote(changed, kept), "\n")
	}
	out := res.Stdout
	if res.Stderr != "" {
		if out != "" {
			out += "\n"
		}
		out += res.Stderr
	}
	if res.StdoutTruncated || res.StderrTruncated {
		out += fmt.Sprintf("\n... (output truncated at %d bytes)", maxShellOutput)
	}
	if errors.Is(context.Cause(runCtx), errBashTimeout) {
		return Result{
			Title:    command,
			IsError:  true,
			ExitCode: -1,
			Output:   fmt.Sprintf("TIMEOUT after %s; the command process tree was terminated. Partial output follows:\n%s", timeout, out),
		}, nil
	}
	if err != nil {
		if ctx.Err() != nil {
			return Result{}, err
		}
		return sandboxStartResult(command, err), nil
	}
	if res.ExitCode != 0 {
		out += sandboxFailureHint
	}
	result := Result{
		Title:    command,
		Output:   out,
		Stdout:   res.Stdout,
		Stderr:   res.Stderr,
		ExitCode: res.ExitCode,
		IsError:  res.ExitCode != 0,
	}
	return result, nil
}

// sandboxFailureHint follows the output of a sandboxed command that failed, so
// the agent can tell a sandbox limit from an ordinary failure and ask once
// instead of guessing.
const sandboxFailureHint = "\n[The command ran inside the OS sandbox: no network, no access to your user profile (tool caches, global packages), writes only inside the workspace, and changes to Git hooks and config, agent or editor config and .env files are undone. If it failed for one of those reasons, retry once with sandbox: false; the user is asked first.]"

func nonZero(code int) int {
	if code == 0 {
		return 1
	}
	return code
}

// sandboxStartResult reports that the OS sandbox refused to start the command.
func sandboxStartResult(command string, err error) Result {
	return Result{
		Title:    command,
		IsError:  true,
		ExitCode: -1,
		Output: fmt.Sprintf("The OS sandbox could not start, so the command did not run: %v. "+
			"Retry with sandbox: false to ask the user to run it outside the sandbox.", err),
	}
}

// sandboxShellEnv builds the child environment for a sandboxed shell. Project
// environment entries are added only when the process does not already define
// the name; temp and cache directories are always redirected under scratch so
// the sandbox keeps them writable.
func sandboxShellEnv(ws *Workspace, scratch string) (map[string]string, error) {
	extra := make(map[string]string)
	fold := runtime.GOOS == "windows"
	seen := make(map[string]bool)
	for _, kv := range os.Environ() {
		if k, _, ok := strings.Cut(kv, "="); ok {
			seen[envKey(k, fold)] = true
		}
	}
	for k, v := range ProjectEnv(ws) {
		if seen[envKey(k, fold)] {
			continue
		}
		extra[k] = v
	}
	goBuild := filepath.Join(scratch, "go-build")
	dirs := []string{scratch, goBuild, filepath.Join(scratch, "npm"), filepath.Join(scratch, "pip")}
	for _, dir := range dirs {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return nil, fmt.Errorf("sandbox scratch directory: %w", err)
		}
	}
	for k, v := range map[string]string{
		"TEMP":             scratch,
		"TMP":              scratch,
		"TMPDIR":           scratch,
		"GOTMPDIR":         goBuild,
		"GOCACHE":          goBuild,
		"npm_config_cache": filepath.Join(scratch, "npm"),
		"PIP_CACHE_DIR":    filepath.Join(scratch, "pip"),
	} {
		extra[k] = v
	}
	return extra, nil
}
