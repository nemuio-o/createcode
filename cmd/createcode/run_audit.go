package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/nemuio-o/createcode/internal/audit"
	"github.com/nemuio-o/createcode/internal/session"
)

// loadAuditSpec builds the completion audit for a goal loop. It returns nil
// when no spec was supplied; callers decide whether that is a warning (the
// legacy path) or an error.
func loadAuditSpec(cwd, goal, path string, commands []string) (*audit.Spec, error) {
	if strings.TrimSpace(path) == "" && len(commands) == 0 {
		return nil, nil
	}
	var spec audit.Spec
	if value := strings.TrimSpace(path); value != "" {
		if strings.HasPrefix(value, "{") {
			loaded, err := audit.Parse([]byte(value))
			if err != nil {
				return nil, fmt.Errorf("audit spec: %w", err)
			}
			spec = loaded
		} else {
			resolved := path
			if !filepath.IsAbs(resolved) {
				resolved = filepath.Join(cwd, resolved)
			}
			loaded, err := audit.LoadFile(resolved)
			if err != nil {
				return nil, err
			}
			spec = loaded
		}
	}
	for i, command := range commands {
		spec.Checks = append(spec.Checks, audit.ShellCheck(fmt.Sprintf("audit-cmd-%d", i+1), command))
	}
	if spec.Goal == "" {
		spec.Goal = goal
	}
	if len(spec.Checks) == 0 {
		return nil, fmt.Errorf("audit spec has no checks (fail-closed)")
	}
	for i := range spec.Checks {
		if spec.Checks[i].Name == "" {
			spec.Checks[i].Name = fmt.Sprintf("check-%d", i+1)
		}
		if spec.Checks[i].Cwd == "" {
			spec.Checks[i].Cwd = cwd
		} else if !filepath.IsAbs(spec.Checks[i].Cwd) {
			spec.Checks[i].Cwd = filepath.Join(cwd, spec.Checks[i].Cwd)
		}
	}
	return &spec, nil
}

type auditEvent struct {
	RunID  string              `json:"run_id,omitempty"`
	Goal   string              `json:"goal,omitempty"`
	Passed bool                `json:"passed"`
	Checks []audit.CheckResult `json:"checks"`
}

// recordAuditEvent persists the independent verdict so the existing events API
// and durable log carry the evidence.
func recordAuditEvent(ctx context.Context, st *session.Store, sessionID, runID, goal string, result audit.Result) error {
	payload, err := json.Marshal(auditEvent{RunID: runID, Goal: goal, Passed: result.Passed, Checks: result.Checks})
	if err != nil {
		return err
	}
	_, err = st.AppendEvent(context.WithoutCancel(ctx), sessionID, "audit", string(payload))
	return err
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

// auditFailureText keeps the failing check names and the retained stdout/stderr
// tails in the operator-visible output. Records are already masked by audit.Run.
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

func warnAuditUndefined(scope string) {
	fmt.Fprintf(os.Stderr, "warning: audit undefined for %s; completion was not independently verified\n", scope)
}

// auditCommandsFromJSON accepts either a single command string or an array of
// command strings, so the HTTP and task-file forms stay forgiving.
func auditCommandsFromJSON(raw json.RawMessage) ([]string, error) {
	value := strings.TrimSpace(string(raw))
	if value == "" || value == "null" {
		return nil, nil
	}
	var one string
	if err := json.Unmarshal(raw, &one); err == nil {
		if strings.TrimSpace(one) == "" {
			return nil, fmt.Errorf("audit command must not be empty")
		}
		return []string{one}, nil
	}
	var many []string
	if err := json.Unmarshal(raw, &many); err != nil {
		return nil, fmt.Errorf("audit command must be a string or an array of strings")
	}
	out := make([]string, 0, len(many))
	for _, command := range many {
		if strings.TrimSpace(command) == "" {
			return nil, fmt.Errorf("audit command must not be empty")
		}
		out = append(out, command)
	}
	return out, nil
}

func logAudit(result audit.Result) {
	fmt.Fprintln(os.Stderr, "audit:", auditSummary(result))
	if !result.Passed {
		if detail := auditFailureText(result); detail != "" {
			fmt.Fprintln(os.Stderr, detail)
		}
	}
}
