package browser

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
)

// ConsoleMessage is one captured browser console entry.
type ConsoleMessage struct {
	Text     string
	Source   string
	Uncaught bool
}

// Console renders url and returns the console messages and uncaught errors the
// browser logged (via `--enable-logging=stderr`).
func Console(ctx context.Context, url string, opts Options) ([]ConsoleMessage, error) {
	exe, err := Find()
	if err != nil {
		return nil, err
	}
	opts = withDefaults(opts)
	dir, err := os.MkdirTemp("", "cc-browser-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	args := append(baseArgs(opts, dir), "--enable-logging=stderr", "--v=1", "--dump-dom", url)
	cmd := exec.CommandContext(ctx, exe, args...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	runErr := cmd.Run()
	msgs := parseConsole(stderr.String())
	if runErr != nil {
		var ee *exec.ExitError
		if !errors.As(runErr, &ee) || len(msgs) == 0 {
			return nil, fmt.Errorf("browser console failed: %w: %s", runErr, lastLine(stderr.String()))
		}
	}
	return msgs, nil
}

// parseConsole extracts CONSOLE lines from Chrome's stderr logging. The format
// is: `[pid:tid:date:INFO:CONSOLE:<line>] "<message>", source: <url>`.
func parseConsole(stderr string) []ConsoleMessage {
	var out []ConsoleMessage
	for _, line := range strings.Split(stderr, "\n") {
		i := strings.Index(line, ":CONSOLE:")
		if i < 0 {
			continue
		}
		rest := line[i+len(":CONSOLE:"):]
		j := strings.Index(rest, "] ")
		if j < 0 {
			continue
		}
		rest = strings.TrimSpace(rest[j+2:])
		m := ConsoleMessage{}
		if strings.HasPrefix(rest, "\"") {
			const sep = "\", source: "
			if k := strings.LastIndex(rest, sep); k > 0 {
				m.Text = rest[1:k]
				m.Source = strings.TrimSpace(rest[k+len(sep):])
			} else {
				m.Text = strings.Trim(rest, "\"")
			}
		} else {
			m.Text = rest
		}
		m.Uncaught = strings.HasPrefix(m.Text, "Uncaught")
		out = append(out, m)
	}
	return out
}

func lastLine(s string) string {
	s = strings.TrimRight(s, "\r\n")
	if i := strings.LastIndexByte(s, '\n'); i >= 0 {
		s = s[i+1:]
	}
	return strings.TrimSpace(s)
}
