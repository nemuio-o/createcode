// Package audit runs an independent, fail-closed completion audit. Every check
// is executed even when an earlier one fails; any failure, timeout or execution
// error makes the whole audit fail.
package audit

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	// DefaultTimeoutSec bounds a check that does not set TimeoutSec.
	DefaultTimeoutSec = 300
	tailLineCount     = 50
	maxOutputBytes    = 1 << 20
	waitDelay         = 5 * time.Second
)

// Spec is one audit request. An empty Checks list is a failed audit, never a
// pass.
type Spec struct {
	Goal   string  `json:"goal,omitempty"`
	Checks []Check `json:"checks"`
}

// Check is one command that must reach ExpectExit. ExpectExit defaults to 0.
type Check struct {
	Name       string   `json:"name"`
	Command    []string `json:"command"`
	Cwd        string   `json:"cwd,omitempty"`
	ExpectExit int      `json:"expect_exit,omitempty"`
	TimeoutSec int      `json:"timeout_sec,omitempty"`
}

// CheckResult is the retained evidence for one check.
type CheckResult struct {
	Name         string   `json:"name"`
	Command      []string `json:"command"`
	ExitCode     int      `json:"exit_code"`
	ExpectedExit int      `json:"expected_exit"`
	Passed       bool     `json:"passed"`
	TimedOut     bool     `json:"timed_out,omitempty"`
	Error        string   `json:"error,omitempty"`
	Stdout       string   `json:"stdout,omitempty"`
	Stderr       string   `json:"stderr,omitempty"`
	DurationMS   int64    `json:"duration_ms"`
}

// Result is the independent verdict plus every check's evidence.
type Result struct {
	Passed bool          `json:"passed"`
	Checks []CheckResult `json:"checks"`
}

// LoadFile reads a JSON or YAML audit spec.
func LoadFile(path string) (Spec, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return Spec{}, err
	}
	spec, jsonErr := Parse(data)
	if jsonErr == nil {
		return spec, nil
	}
	spec, yamlErr := parseYAML(data)
	if yamlErr == nil {
		return spec, nil
	}
	if ext := strings.ToLower(filepath.Ext(path)); ext == ".yaml" || ext == ".yml" {
		return Spec{}, fmt.Errorf("audit spec %s: %w", path, yamlErr)
	}
	return Spec{}, fmt.Errorf("audit spec %s: %w", path, jsonErr)
}

// Parse decodes an inline JSON audit spec.
func Parse(data []byte) (Spec, error) {
	var spec Spec
	if err := json.Unmarshal(data, &spec); err != nil {
		return Spec{}, err
	}
	return spec, nil
}

// ShellCheck builds a check that runs a shell command string, matching the
// --done style.
func ShellCheck(name, command string) Check {
	if runtime.GOOS == "windows" {
		return Check{Name: name, Command: []string{"cmd", "/C", command}}
	}
	return Check{Name: name, Command: []string{"sh", "-c", command}}
}

// Run executes every check and returns a passing result only when all checks
// pass. The returned Checks slice always has one entry per spec check, except
// for an empty spec, which fails without evidence.
func Run(ctx context.Context, spec Spec) Result {
	res := Result{Checks: make([]CheckResult, 0, len(spec.Checks))}
	if len(spec.Checks) == 0 {
		return res
	}
	secrets := secretValues(os.Environ())
	passed := true
	for _, check := range spec.Checks {
		cr := runCheck(ctx, check, secrets)
		if !cr.Passed {
			passed = false
		}
		res.Checks = append(res.Checks, cr)
	}
	res.Passed = passed
	return res
}

func runCheck(ctx context.Context, check Check, secrets []string) CheckResult {
	cr := CheckResult{
		Name:         check.Name,
		Command:      maskArgs(check.Command, secrets),
		ExpectedExit: check.ExpectExit,
	}
	if check.ExpectExit < 0 {
		cr.ExitCode = -1
		cr.Error = "expect_exit must be >= 0"
		return cr
	}
	if len(check.Command) == 0 {
		cr.ExitCode = -1
		cr.Error = "no command"
		return cr
	}

	timeout := check.TimeoutSec
	if timeout <= 0 {
		timeout = DefaultTimeoutSec
	}
	runCtx, cancel := context.WithTimeout(ctx, time.Duration(timeout)*time.Second)
	defer cancel()

	stdout := &tailBuffer{max: maxOutputBytes}
	stderr := &tailBuffer{max: maxOutputBytes}
	cmd := exec.CommandContext(runCtx, check.Command[0], check.Command[1:]...)
	cmd.Dir = check.Cwd
	cmd.Stdout = stdout
	cmd.Stderr = stderr
	// A shell check can leave grandchildren holding the output pipes after the
	// context deadline. Bound Wait so a timeout always produces a verdict.
	cmd.WaitDelay = waitDelay

	started := time.Now()
	runErr := cmd.Run()
	cr.DurationMS = time.Since(started).Milliseconds()
	cr.Stdout = tailLines(mask(stdout.String(), secrets), tailLineCount)
	cr.Stderr = tailLines(mask(stderr.String(), secrets), tailLineCount)

	startErr := runErr
	var exitErr *exec.ExitError
	switch {
	case runErr == nil:
		cr.ExitCode = 0
	case errors.As(runErr, &exitErr):
		cr.ExitCode = exitErr.ExitCode()
		startErr = nil
	default:
		cr.ExitCode = -1
		cr.Error = mask(runErr.Error(), secrets)
	}

	switch {
	case errors.Is(ctx.Err(), context.Canceled):
		cr.Error = "context canceled"
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		cr.TimedOut = true
		cr.Error = "audit deadline exceeded"
	case errors.Is(runCtx.Err(), context.DeadlineExceeded):
		cr.TimedOut = true
		cr.Error = fmt.Sprintf("timed out after %ds", timeout)
	case startErr != nil:
		// cr.Error already holds the start failure.
	case cr.ExitCode != check.ExpectExit:
		cr.Error = fmt.Sprintf("exit code %d, want %d", cr.ExitCode, check.ExpectExit)
	}

	cr.Passed = cr.Error == "" && !cr.TimedOut && cr.ExitCode == check.ExpectExit
	return cr
}

func maskArgs(args []string, secrets []string) []string {
	if args == nil {
		return nil
	}
	out := make([]string, len(args))
	for i, arg := range args {
		out[i] = mask(arg, secrets)
	}
	return out
}

func mask(s string, secrets []string) string {
	for _, secret := range secrets {
		s = strings.ReplaceAll(s, secret, "***")
	}
	return s
}

// secretValues collects environment values whose names mark them as sensitive.
// Values are sorted longest first so a shorter value cannot partially mask a
// longer one.
func secretValues(env []string) []string {
	values := make([]string, 0)
	seen := map[string]bool{}
	for _, entry := range env {
		name, value, ok := strings.Cut(entry, "=")
		if !ok || value == "" || seen[value] {
			continue
		}
		up := strings.ToUpper(name)
		if strings.Contains(up, "_KEY") || strings.Contains(up, "TOKEN") || strings.Contains(up, "PASSWORD") {
			seen[value] = true
			values = append(values, value)
		}
	}
	sort.Slice(values, func(i, j int) bool { return len(values[i]) > len(values[j]) })
	return values
}

func tailLines(s string, n int) string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.ReplaceAll(s, "\r", "\n")
	s = strings.TrimRight(s, "\n")
	if s == "" {
		return ""
	}
	lines := strings.Split(s, "\n")
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return strings.Join(lines, "\n")
}

// tailBuffer keeps only the last max bytes so a runaway command cannot exhaust
// memory.
type tailBuffer struct {
	mu  sync.Mutex
	buf []byte
	max int
}

func (b *tailBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.buf = append(b.buf, p...)
	if len(b.buf) > b.max {
		b.buf = append(b.buf[:0], b.buf[len(b.buf)-b.max:]...)
	}
	return len(p), nil
}

func (b *tailBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return string(b.buf)
}
