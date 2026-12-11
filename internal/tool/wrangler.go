package tool

// Shared plumbing for the Cloudflare tools (cf_logs and d1_query). Both run the
// wrangler CLI from the workspace and need approval. The executable is looked
// up per call so a missing wrangler gives a clear error instead of a shell
// failure, and no credential value is ever echoed.

import (
	"context"
	"errors"
	"os/exec"
	"strings"
	"time"
)

const (
	cfLogsDefaultSeconds = 15
	cfLogsMaxSeconds     = 120
	cfLogsMaxLines       = 500
	d1DefaultRowLimit    = 100
	d1MaxRowLimit        = 500
	d1MaxSQLLength       = 8000
	d1RunTimeout         = 90 * time.Second
)

// wranglerExec runs wrangler with args in dir. Tests inject a fake so they never
// run the real CLI.
type wranglerExec func(ctx context.Context, dir string, args []string) (stdout, stderr string, err error)

// errWranglerMissing is returned when the CLI is not on PATH.
var errWranglerMissing = errors.New("wrangler is not installed or not on PATH; install it with `npm install -g wrangler`")

// runWrangler executes the real wrangler binary with bounded output.
func runWrangler(ctx context.Context, dir string, args []string) (string, string, error) {
	if _, err := exec.LookPath("wrangler"); err != nil {
		return "", "", errWranglerMissing
	}
	cmd := exec.CommandContext(ctx, "wrangler", args...)
	cmd.Dir = dir
	cmd.WaitDelay = 3 * time.Second
	out := &boundedBuffer{max: 4 << 20}
	errb := &boundedBuffer{max: 64 << 10}
	cmd.Stdout = out
	cmd.Stderr = errb
	err := cmd.Run()
	return out.String(), errb.String(), err
}

// boundedBuffer keeps at most max bytes so a runaway command cannot exhaust
// memory.
type boundedBuffer struct {
	buf []byte
	max int
}

func (b *boundedBuffer) Write(p []byte) (int, error) {
	n := len(p)
	if remaining := b.max - len(b.buf); remaining > 0 {
		if len(p) > remaining {
			p = p[:remaining]
		}
		b.buf = append(b.buf, p...)
	}
	return n, nil
}

func (b *boundedBuffer) String() string { return string(b.buf) }

// wranglerArgs builder helpers are kept separate so the command line can be
// asserted in tests without running anything.
func cfLogsArgs(worker string, lines int) []string {
	args := []string{"tail"}
	if strings.TrimSpace(worker) != "" {
		args = append(args, worker)
	}
	return append(args, "--format", "json")
}

func d1Args(db, sql string) []string {
	return []string{"d1", "execute", db, "--command", sql, "--json"}
}

// leadingFlag reports whether a user-supplied name would be parsed by wrangler
// as a flag rather than a positional argument.
func leadingFlag(name string) bool {
	return strings.HasPrefix(strings.TrimSpace(name), "-")
}

func clampSeconds(s int) int {
	switch {
	case s <= 0:
		return cfLogsDefaultSeconds
	case s > cfLogsMaxSeconds:
		return cfLogsMaxSeconds
	default:
		return s
	}
}

func clampLimit(n, def, max int) int {
	switch {
	case n <= 0:
		return def
	case n > max:
		return max
	default:
		return n
	}
}

func scrubSecrets(text string) string { return scrubSecretValues(text) }

// requireWrangler reports a clear error when the CLI is absent, unless a fake
// runner is injected.
func requireWrangler(run wranglerExec) error {
	if run != nil {
		return nil
	}
	if _, err := exec.LookPath("wrangler"); err != nil {
		return errWranglerMissing
	}
	return nil
}
