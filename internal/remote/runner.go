package remote

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"time"
)

// MaxOutput bounds the captured stdout+stderr combined.
const MaxOutput = 1 << 20

// Runner executes SSH commands through the system ssh/scp binaries. Zero-value
// fields use the defaults; tests may point ConfigPath or the command names at
// local fixtures.
type Runner struct {
	ConfigPath string
	SSHCommand string
	SCPCommand string
}

// NewRunner returns a runner using the standard config and binaries.
func NewRunner() *Runner { return &Runner{} }

// Run executes command words on host. The host's configured workdir is applied
// automatically. The returned exit is -1 for local failures, timeouts, and
// cancellation; otherwise it is the remote command's exit status.
func (r *Runner) Run(ctx context.Context, host string, command []string, timeout time.Duration) (stdout, stderr string, exit int) {
	return r.RunIn(ctx, host, "", command, timeout)
}

// RunIn is Run with a caller-supplied workdir. An empty cwd falls back to the
// host's configured workdir.
func (r *Runner) RunIn(ctx context.Context, host, cwd string, command []string, timeout time.Duration) (stdout, stderr string, exit int) {
	h, err := r.lookup(host)
	if err != nil {
		return "", err.Error(), -1
	}
	if len(command) == 0 {
		return "", "empty remote command", -1
	}
	remote := quoteCommand(command)
	return r.exec(ctx, h, host, cwd, remote, timeout)
}

// RunShell executes a shell command string on host. The command is passed to
// the remote login shell as-is (the same contract as the local bash tool).
func (r *Runner) RunShell(ctx context.Context, host, cwd, command string, timeout time.Duration) (stdout, stderr string, exit int) {
	h, err := r.lookup(host)
	if err != nil {
		return "", err.Error(), -1
	}
	if strings.TrimSpace(command) == "" {
		return "", "empty remote command", -1
	}
	return r.exec(ctx, h, host, cwd, command, timeout)
}

func (r *Runner) exec(ctx context.Context, h Host, alias, cwd, command string, timeout time.Duration) (string, string, int) {
	args := sshArgs(h, alias, cwd, command)
	return r.run(ctx, r.sshCommand(), args, timeout)
}

// CopyTo copies a local file to host:path.
func (r *Runner) CopyTo(ctx context.Context, host, localPath, remotePath string) error {
	return r.copy(ctx, host, true, localPath, remotePath)
}

// CopyFrom copies host:path to a local file.
func (r *Runner) CopyFrom(ctx context.Context, host, remotePath, localPath string) error {
	return r.copy(ctx, host, false, localPath, remotePath)
}

func (r *Runner) copy(ctx context.Context, host string, toRemote bool, localPath, remotePath string) error {
	h, err := r.lookup(host)
	if err != nil {
		return err
	}
	if localPath == "" || remotePath == "" {
		return errors.New("local and remote paths must not be empty")
	}
	if strings.ContainsRune(localPath, 0) || strings.ContainsRune(remotePath, 0) {
		return errors.New("copy path contains a NUL byte")
	}
	remote := h.destination(host) + ":" + quoteRemotePath(remotePath)
	args := scpArgs(h, localPath, remote, toRemote)
	stdout, stderr, exit := r.run(ctx, r.scpCommand(), args, 0)
	if exit == 0 {
		return nil
	}
	msg := strings.TrimSpace(stderr)
	if msg == "" {
		msg = strings.TrimSpace(stdout)
	}
	if msg == "" {
		msg = fmt.Sprintf("scp exited with status %d", exit)
	}
	return fmt.Errorf("scp: %s", msg)
}

func (r *Runner) lookup(alias string) (Host, error) {
	path := r.ConfigPath
	if strings.TrimSpace(path) == "" {
		path = ConfigPath()
	}
	cfg, err := LoadConfig(path)
	if err != nil {
		return Host{}, err
	}
	return cfg.Lookup(alias)
}

func (r *Runner) sshCommand() string {
	if strings.TrimSpace(r.SSHCommand) != "" {
		return r.SSHCommand
	}
	return "ssh"
}

func (r *Runner) scpCommand() string {
	if strings.TrimSpace(r.SCPCommand) != "" {
		return r.SCPCommand
	}
	return "scp"
}

func sshArgs(h Host, alias, cwd, command string) []string {
	args := []string{"-o", "BatchMode=yes", "-o", "StrictHostKeyChecking=accept-new"}
	if h.Port != 0 {
		args = append(args, "-p", strconv.Itoa(h.Port))
	}
	if h.Identity != "" {
		args = append(args, "-i", h.Identity)
	}
	args = append(args, "--", h.destination(alias))
	return append(args, remoteCommand(h.Workdir, cwd, command))
}

func scpArgs(h Host, localPath, remoteDestination string, toRemote bool) []string {
	args := []string{"-o", "BatchMode=yes", "-o", "StrictHostKeyChecking=accept-new"}
	if h.Port != 0 {
		args = append(args, "-P", strconv.Itoa(h.Port))
	}
	if h.Identity != "" {
		args = append(args, "-i", h.Identity)
	}
	args = append(args, "--")
	if toRemote {
		return append(args, localPath, remoteDestination)
	}
	return append(args, remoteDestination, localPath)
}

// remoteCommand prefixes the configured workdir (or an explicit cwd) with a
// quoted POSIX shell cd. command is already shell-ready.
func remoteCommand(workdir, cwd, command string) string {
	dir := strings.TrimSpace(cwd)
	if dir == "" {
		dir = strings.TrimSpace(workdir)
	}
	if dir == "" {
		return command
	}
	return "cd -- " + quoteArg(dir) + " && " + command
}

// quoteCommand quotes each argument for the remote POSIX shell.
func quoteCommand(command []string) string {
	quoted := make([]string, len(command))
	for i, arg := range command {
		quoted[i] = quoteArg(arg)
	}
	return strings.Join(quoted, " ")
}

// quoteArg wraps a value in single quotes, escaping embedded single quotes.
func quoteArg(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// quoteRemotePath quotes a remote path for scp when it contains characters the
// remote shell would otherwise split or interpret. Glob and tilde characters
// are left alone so scp's usual remote expansion keeps working.
func quoteRemotePath(p string) string {
	if strings.HasPrefix(p, "-") {
		p = "./" + p
	}
	if strings.IndexFunc(p, func(r rune) bool {
		return r <= ' ' || strings.ContainsRune("'\"\\$`;&|<>()", r)
	}) < 0 {
		return p
	}
	return quoteArg(p)
}

// run starts name and captures at most MaxOutput bytes across stdout and
// stderr. On timeout or cancellation it terminates the child's process tree,
// never other processes.
func (r *Runner) run(ctx context.Context, name string, args []string, timeout time.Duration) (string, string, int) {
	if err := ctx.Err(); err != nil {
		return "", "ssh: cancelled", -1
	}
	if timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, timeout)
		defer cancel()
	}
	cmd := exec.Command(name, args...)
	prepareProcess(cmd)
	budget := &outputBudget{remaining: MaxOutput}
	stdout := &limitBuffer{budget: budget, max: MaxOutput}
	stderr := &limitBuffer{budget: budget, max: MaxOutput}
	cmd.Stdout = stdout
	cmd.Stderr = stderr
	if err := cmd.Start(); err != nil {
		return "", "ssh: " + err.Error(), -1
	}
	waited := make(chan error, 1)
	go func() { waited <- cmd.Wait() }()
	var runErr error
	select {
	case runErr = <-waited:
	case <-ctx.Done():
		// Prefer an already-finished child over signalling it: killing by PID
		// after exit risks touching a recycled PID on Windows.
		select {
		case runErr = <-waited:
			return stdout.text(), stderr.text(), exitStatus(runErr)
		default:
		}
		killProcessTree(cmd)
		<-waited
		msg := "ssh: cancelled"
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			msg = fmt.Sprintf("ssh: timed out after %s", timeout)
		}
		return stdout.text(), joinStderr(stderr.text(), msg), -1
	}
	return stdout.text(), stderr.text(), exitStatus(runErr)
}

func joinStderr(stderr, msg string) string {
	if stderr == "" {
		return msg
	}
	if !strings.HasSuffix(stderr, "\n") {
		stderr += "\n"
	}
	return stderr + msg
}

func exitStatus(err error) int {
	if err == nil {
		return 0
	}
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		return ee.ExitCode()
	}
	return -1
}

// outputBudget is shared by stdout and stderr so their combined size cannot
// exceed MaxOutput.
type outputBudget struct {
	mu        sync.Mutex
	remaining int
}

type limitBuffer struct {
	budget    *outputBudget
	buf       bytes.Buffer
	max       int
	truncated bool
}

func (b *limitBuffer) Write(p []byte) (int, error) {
	b.budget.mu.Lock()
	defer b.budget.mu.Unlock()
	if b.truncated {
		return len(p), nil
	}
	remaining := b.budget.remaining
	if remaining <= 0 {
		b.truncated = true
		return len(p), nil
	}
	if len(p) > remaining {
		_, _ = b.buf.Write(p[:remaining])
		b.budget.remaining = 0
		b.truncated = true
		return len(p), nil
	}
	_, _ = b.buf.Write(p)
	b.budget.remaining -= len(p)
	return len(p), nil
}

func (b *limitBuffer) text() string {
	b.budget.mu.Lock()
	defer b.budget.mu.Unlock()
	out := b.buf.String()
	if b.truncated {
		out += fmt.Sprintf("\n... (output truncated at %d bytes)", b.max)
	}
	return out
}
