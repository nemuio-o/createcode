package server

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strconv"
	"strings"

	"github.com/nemuio-o/createcode/internal/agent"
	"github.com/nemuio-o/createcode/internal/audit"
	"github.com/nemuio-o/createcode/internal/session"
)

func warnAuditUndefined(scope string) {
	fmt.Fprintf(os.Stderr, "warning: audit undefined for %s; completion was not independently verified\n", scope)
}

func auditSummary(result audit.Result) string {
	if result.Passed {
		return fmt.Sprintf("passed (%d check(s))", len(result.Checks))
	}
	if len(result.Checks) == 0 {
		return "failed (no checks)"
	}
	for _, check := range result.Checks {
		if check.Passed {
			continue
		}
		name := check.Name
		if name == "" {
			name = "check"
		}
		switch {
		case check.TimedOut:
			return fmt.Sprintf("failed: %s timed out", name)
		case check.Error != "":
			return fmt.Sprintf("failed: %s: %s", name, check.Error)
		default:
			return fmt.Sprintf("failed: %s exited %d, want %d", name, check.ExitCode, check.ExpectedExit)
		}
	}
	return "failed"
}

func auditFailureText(result audit.Result) string {
	if result.Passed {
		return ""
	}
	if len(result.Checks) == 0 {
		return "no audit checks were defined"
	}
	var b strings.Builder
	for _, check := range result.Checks {
		if check.Passed {
			continue
		}
		name := check.Name
		if name == "" {
			name = "check"
		}
		switch {
		case check.TimedOut:
			fmt.Fprintf(&b, "%s: timed out\n", name)
		case check.Error != "":
			fmt.Fprintf(&b, "%s: %s\n", name, check.Error)
		default:
			fmt.Fprintf(&b, "%s: exit code %d, want %d\n", name, check.ExitCode, check.ExpectedExit)
		}
		if check.Stdout != "" {
			fmt.Fprintf(&b, "%s stdout (tail):\n%s\n", name, check.Stdout)
		}
		if check.Stderr != "" {
			fmt.Fprintf(&b, "%s stderr (tail):\n%s\n", name, check.Stderr)
		}
	}
	return strings.TrimSpace(b.String())
}

func logAudit(result audit.Result) {
	fmt.Fprintln(os.Stderr, "audit:", auditSummary(result))
	if !result.Passed {
		if detail := auditFailureText(result); detail != "" {
			fmt.Fprintln(os.Stderr, detail)
		}
	}
}

func recordAuditEvent(ctx context.Context, st *session.Store, sessionID, runID, goal string, result audit.Result) error {
	payload, err := json.Marshal(auditEvent{RunID: runID, Goal: goal, Passed: result.Passed, Checks: result.Checks})
	if err != nil {
		return err
	}
	_, err = st.AppendEvent(context.WithoutCancel(ctx), sessionID, "audit", string(payload))
	return err
}

type auditEvent struct {
	RunID  string              `json:"run_id,omitempty"`
	Goal   string              `json:"goal,omitempty"`
	Passed bool                `json:"passed"`
	Checks []audit.CheckResult `json:"checks"`
}

func autoContinueFromEnv() bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv("CREATECODE_AUTO_CONTINUE"))) {
	case "1", "true", "yes", "on":
		return true
	}
	return false
}

func autoContinueMaxFromEnv() int {
	if v := strings.TrimSpace(os.Getenv("CREATECODE_AUTO_CONTINUE_MAX")); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			return n
		}
	}
	return agent.DefaultAutoContinueMax
}
