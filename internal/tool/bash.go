package tool

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/nemuio-o/createcode/internal/config"
	"github.com/nemuio-o/createcode/internal/risk"
)

// maxShellOutput bounds a command's captured output so a runaway process cannot
// exhaust memory or the context window.
const maxShellOutput = 1 << 20

const (
	defaultBashTimeout = 120 * time.Second
	maxBashTimeout     = 10 * time.Minute
	minBashTimeout     = time.Second
)

var errBashTimeout = errors.New("bash command timed out")

type BashTool struct{ WS *Workspace }

func (BashTool) Name() string { return "bash" }
func (BashTool) Description() string {
	return "Run a shell command in the workspace and return its combined output. On Windows the command runs with cmd.exe (cmd /C); on other systems it runs with sh -c. Write syntax for the matching shell. The default timeout is 120 seconds; set timeout_ms from 1000 to 600000 for a different limit. Use background_jobs for work that should continue beyond 10 minutes."
}
func (BashTool) RequiresApproval() bool { return true }
func (BashTool) Parameters() json.RawMessage {
	return json.RawMessage(`{"type":"object","properties":{"command":{"type":"string"},"timeout_ms":{"type":"integer","minimum":1000,"maximum":600000,"description":"Command timeout in milliseconds. Defaults to 120000. Use background_jobs for longer work."},"sandbox":{"type":"boolean","description":"Leave unset to run inside the OS sandbox when it is on. Set false only when the command needs the network or files outside the workspace; the user is then asked to approve it."}},"required":["command"]}`)
}

func (t BashTool) Run(ctx context.Context, raw json.RawMessage) (Result, error) {
	var a struct {
		Command   string `json:"command"`
		TimeoutMS *int   `json:"timeout_ms"`
		Sandbox   *bool  `json:"sandbox"`
	}
	if err := json.Unmarshal(raw, &a); err != nil {
		return Result{}, err
	}
	if t.WS != nil {
		if err := t.WS.CheckCommand(a.Command); err != nil {
			return Result{}, err
		}
	}
	timeout := defaultBashTimeout
	if a.TimeoutMS != nil {
		if *a.TimeoutMS < int(minBashTimeout/time.Millisecond) || *a.TimeoutMS > int(maxBashTimeout/time.Millisecond) {
			return Result{}, fmt.Errorf("timeout_ms must be between %d and %d", minBashTimeout/time.Millisecond, maxBashTimeout/time.Millisecond)
		}
		timeout = time.Duration(*a.TimeoutMS) * time.Millisecond
	}
	if t.WS != nil && t.WS.ShellSandbox != nil && t.WS.ShellSandbox.Risk != nil {
		var sandboxArg any
		if a.Sandbox != nil {
			sandboxArg = *a.Sandbox
		}
		if risk.SandboxedShell(*t.WS.ShellSandbox.Risk, a.Command, sandboxArg) {
			return runSandboxedShell(ctx, t.WS, a.Command, timeout)
		}
	}
	return RunShellEnvTimeout(ctx, t.WS.Root, a.Command, ProjectEnv(t.WS), timeout)
}

// ProjectEnv returns the project-configured environment variables from the
// merged user/project .createcode/config (`env.NAME = value`).
func ProjectEnv(ws *Workspace) map[string]string {
	if ws == nil {
		return nil
	}
	return config.ResolveEnvFor(ws.Root, ws.Profile)
}

// runShell executes a command with the OS shell in dir and returns combined output.
func RunShell(ctx context.Context, dir, command string) (Result, error) {
	return RunShellEnv(ctx, dir, command, nil)
}

// RunShellInput runs a shell command like RunShell with the given stdin.
func RunShellInput(ctx context.Context, dir, command, stdin string) (Result, error) {
	return runShell(ctx, dir, command, nil, stdin, 0)
}

// RunShellEnv runs a shell command like RunShell, additionally injecting extra
// environment variables. Existing process variables win: a key already present
// in the process environment is never overridden.
func RunShellEnv(ctx context.Context, dir, command string, extra map[string]string) (Result, error) {
	var env []string
	if len(extra) > 0 {
		env = mergeEnv(extra)
	}
	return runShell(ctx, dir, command, env, "", 0)
}

// RunShellEnvTimeout runs a shell command with the supplied environment and a
// per-command deadline. A timeout terminates the command tree and returns the
// captured partial output as an error result so the agent can decide what to do.
func RunShellEnvTimeout(ctx context.Context, dir, command string, extra map[string]string, timeout time.Duration) (Result, error) {
	var env []string
	if len(extra) > 0 {
		env = mergeEnv(extra)
	}
	return runShell(ctx, dir, command, env, "", timeout)
}

// RunShellWithEnv runs a shell command with exactly the given child environment
// (KEY=VALUE). A nil env inherits the process environment.
func RunShellWithEnv(ctx context.Context, dir, command string, env []string) (Result, error) {
	return runShell(ctx, dir, command, env, "", 0)
}

func runShell(ctx context.Context, dir, command string, env []string, stdin string, timeout time.Duration) (Result, error) {
	if command == "" {
		return Result{}, fmt.Errorf("empty command")
	}
	runCtx := ctx
	cancel := func() {}
	if timeout > 0 {
		runCtx, cancel = context.WithTimeoutCause(ctx, timeout, errBashTimeout)
	}
	defer cancel()
	if err := runCtx.Err(); err != nil {
		return Result{}, err
	}
	var cmd *exec.Cmd
	if runtime.GOOS == "windows" {
		cmd = exec.Command("cmd", "/C", command)
	} else {
		cmd = exec.Command("sh", "-c", command)
	}
	cmd.Dir = dir
	if env != nil {
		cmd.Env = env
	}
	if stdin != "" {
		cmd.Stdin = strings.NewReader(stdin)
	}
	lim := &limitedBuffer{max: maxShellOutput}
	stdout := &limitedBuffer{max: maxShellOutput}
	stderr := &limitedBuffer{max: maxShellOutput}
	cmd.Stdout = io.MultiWriter(lim, stdout)
	cmd.Stderr = io.MultiWriter(lim, stderr)
	processTree := newShellProcessTree()
	if err := processTree.prepare(cmd); err != nil {
		return Result{}, shellProcessFailure("prepare", err)
	}
	if err := processTree.start(cmd); err != nil {
		processTree.close()
		return Result{}, shellProcessFailure("start", err)
	}
	defer processTree.close()
	waited := make(chan error, 1)
	go func() { waited <- cmd.Wait() }()
	var runErr error
	timedOut := false
	select {
	case runErr = <-waited:
	case <-runCtx.Done():
		// Prefer an already-finished process over signalling a possibly recycled
		// PID when completion races the deadline.
		select {
		case runErr = <-waited:
		default:
			processTree.kill(cmd)
			runErr = <-waited
			timedOut = errors.Is(context.Cause(runCtx), errBashTimeout)
		}
	}
	out := lim.buf.String()
	if lim.truncated {
		out += fmt.Sprintf("\n... (output truncated at %d bytes)", maxShellOutput)
	}
	exitCode := 0
	if runErr != nil {
		exitCode = -1
		var ee *exec.ExitError
		if errors.As(runErr, &ee) {
			exitCode = ee.ExitCode()
		}
	}
	res := Result{Title: command, Output: out, Stdout: stdout.buf.String(), Stderr: stderr.buf.String(), ExitCode: exitCode}
	if runErr != nil {
		res.IsError = true
		res.Output = fmt.Sprintf("%s\n%s", out, runErr)
	}
	if timedOut {
		res.IsError = true
		res.ExitCode = -1
		res.Output = fmt.Sprintf("TIMEOUT after %s; the command process tree was terminated. Partial output follows:\n%s", timeout, out)
	}
	return res, nil
}

// limitedBuffer keeps at most max bytes and records whether the rest was dropped.
type limitedBuffer struct {
	mu        sync.Mutex
	buf       bytes.Buffer
	max       int
	truncated bool
}

func (w *limitedBuffer) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.truncated {
		return len(p), nil
	}
	remaining := w.max - w.buf.Len()
	if remaining <= 0 {
		w.truncated = true
		return len(p), nil
	}
	if len(p) > remaining {
		_, _ = w.buf.Write(p[:remaining])
		w.truncated = true
		return len(p), nil
	}
	_, _ = w.buf.Write(p)
	return len(p), nil
}

// secretKeyTokens are substrings that mark an environment variable as sensitive.
// Kept intentionally narrow to avoid stripping unrelated variables (e.g. AUTH is
// not listed, so SSH_AUTH_SOCK and GIT_AUTHOR_* survive).
var secretKeyTokens = []string{"SECRET", "PASSWORD", "PASSWD", "CREDENTIAL", "PASSPHRASE", "API_KEY", "APIKEY", "PRIVATE_KEY", "ACCESS_KEY"}

// isSecretKey reports whether an environment variable name looks sensitive.
func isSecretKey(key string) bool {
	up := strings.ToUpper(key)
	for _, t := range secretKeyTokens {
		if strings.Contains(up, t) {
			return true
		}
	}
	// TOKEN only as a whole segment so TOKENIZERS_PARALLELISM is kept.
	for _, seg := range strings.FieldsFunc(up, func(r rune) bool { return r == '_' || r == '-' }) {
		if seg == "TOKEN" {
			return true
		}
	}
	return false
}

// SanitizeEnv returns env without any secret-like variables, for isolated
// execution (PATH/HOME/etc. are kept).
func SanitizeEnv(env []string) []string {
	out := make([]string, 0, len(env))
	for _, kv := range env {
		k, _, _ := strings.Cut(kv, "=")
		if isSecretKey(k) {
			continue
		}
		out = append(out, kv)
	}
	return out
}

// SanitizedEnv returns the process environment with secret-like variables removed.
func SanitizedEnv() []string { return SanitizeEnv(os.Environ()) }

// SanitizedEnvNames returns the names of the non-secret process environment
// variables, excluding Git directory/config redirection. It is the allowlist a
// sandboxed child receives.
func SanitizedEnvNames() []string {
	seen := make(map[string]bool)
	var names []string
	for _, entry := range SanitizedEnv() {
		key, _, ok := strings.Cut(entry, "=")
		if !ok || strings.TrimSpace(key) == "" {
			continue
		}
		upper := strings.ToUpper(key)
		if strings.HasPrefix(upper, "GIT_") || seen[upper] {
			continue
		}
		seen[upper] = true
		names = append(names, key)
	}
	return names
}

// mergeEnv returns the process environment plus any extra variables whose key
// is not already set. On Windows, keys are compared case-insensitively so the
// process environment is never overridden (e.g. PATH vs Path).
func mergeEnv(extra map[string]string) []string {
	env := os.Environ()
	fold := runtime.GOOS == "windows"
	seen := make(map[string]bool, len(env))
	for _, kv := range env {
		if k, _, ok := strings.Cut(kv, "="); ok {
			seen[envKey(k, fold)] = true
		}
	}
	for k, v := range extra {
		if seen[envKey(k, fold)] {
			continue
		}
		env = append(env, k+"="+v)
	}
	return env
}

func envKey(k string, fold bool) string {
	if fold {
		return strings.ToUpper(k)
	}
	return k
}
