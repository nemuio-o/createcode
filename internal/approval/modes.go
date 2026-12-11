package approval

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/nemuio-o/createcode/internal/risk"
)

// Mode selects how approval prompts are automated.
type Mode string

const (
	// ModeSandbox (the default) runs boundary-tier calls without a prompt:
	// file edits inside the workspace and shell commands inside the OS sandbox.
	// High-risk calls (network, destructive, outside the workspace, protected
	// paths, outside the approved contract plan) stop at the approval gate.
	// Without a risk context it behaves like ModeAsk.
	ModeSandbox Mode = "sandbox"
	// ModeAsk keeps the interactive prompt for every call.
	ModeAsk Mode = "ask"
	// ModeClassify auto-approves only commands proven read-only by
	// ClassifyCommand; everything else still prompts.
	ModeClassify Mode = "classify"
	// ModeBypass approves everything except deny-list matches.
	ModeBypass Mode = "bypass"
)

// ParseMode normalizes a configured mode. Empty selects ModeSandbox. Unknown
// values fall back to ModeAsk, so a typo can never turn prompts off.
func ParseMode(raw string) Mode {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", "sandbox", "auto":
		return ModeSandbox
	case "classify":
		return ModeClassify
	case "bypass", "yolo":
		return ModeBypass
	default:
		return ModeAsk
	}
}

// ReasonUntrustedWorkspace is the reason code for a shell command that would
// run inside the sandbox but still asks because the folder is not trusted.
const ReasonUntrustedWorkspace = "risk_untrusted_workspace"

// ModeFromEnv reads CREATECODE_APPROVAL_MODE. yolo (the --yolo flag) wins over
// the environment; without it bypass is possible only when the environment says
// so explicitly. Nothing enables bypass implicitly.
func ModeFromEnv(yolo bool) Mode {
	if yolo {
		return ModeBypass
	}
	return ParseMode(os.Getenv("CREATECODE_APPROVAL_MODE"))
}

// Verdict is the classifier's decision for one shell command.
type Verdict struct {
	Auto   bool
	Reason string
}

// readOnlyCommands is an exact-match allowlist of commands that cannot mutate
// the workspace. Entries are whole command lines on purpose: a flag or argument
// that is not listed keeps the call on the prompt path.
var readOnlyCommands = map[string]bool{
	"git status":             true,
	"git status --short":     true,
	"git status --porcelain": true,
	"git diff":               true,
	"git diff --stat":        true,
	"git diff --cached":      true,
	"git log":                true,
	"git log --oneline":      true,
	"git show":               true,
	"git show --stat":        true,
	"go build":               true,
	"go build ./...":         true,
	"go vet":                 true,
	"go vet ./...":           true,
	"go test":                true,
	"go test ./...":          true,
	"go test ./... -count=1": true,
	"ls":                     true,
	"dir":                    true,
	"cat":                    true,
	"type":                   true,
	"Get-Content":            true,
	"node --version":         true,
}

// ClassifyCommand decides whether cmd is safe to auto-approve. It reuses the
// existing command analysis: deny patterns are checked against the whole
// command with MatchCommand, and any shell control operator (redirect, pipe,
// chain, substitution) disqualifies the command before the allowlist is
// consulted. The check is intentionally conservative: only an exact allowlist
// entry is approved.
func ClassifyCommand(cmd string, denyCMDs []string) Verdict {
	return ClassifyCommandRestricted(cmd, denyCMDs, false)
}

// ClassifyCommandRestricted is ClassifyCommand with a Restricted Mode flag.
// When restricted, an allowlist entry that builds or runs repository code (its
// first two words are go build, go vet, or go test) is not auto-approved: an
// untrusted repository could ship tests or build scripts that execute code, so
// the call falls through to the prompt.
func ClassifyCommandRestricted(cmd string, denyCMDs []string, restricted bool) Verdict {
	cmd = strings.Join(strings.Fields(cmd), " ")
	if cmd == "" {
		return Verdict{Reason: "empty command"}
	}
	if hasShellControl(cmd) {
		return Verdict{Reason: "contains a shell control operator"}
	}
	for _, pat := range denyCMDs {
		if MatchCommand(pat, cmd) {
			return Verdict{Reason: "matches a deny pattern"}
		}
	}
	if readOnlyCommands[cmd] {
		if restricted && runsRepositoryCode(cmd) {
			return Verdict{Reason: "runs repository code; the folder is not trusted"}
		}
		return Verdict{Auto: true, Reason: "read-only allowlist"}
	}
	return Verdict{Reason: "not on the read-only allowlist"}
}

// runsRepositoryCode reports whether cmd starts with a command that builds or
// executes the repository (go build, go vet, go test).
func runsRepositoryCode(cmd string) bool {
	fields := strings.Fields(cmd)
	if len(fields) < 2 {
		return false
	}
	switch fields[0] + " " + fields[1] {
	case "go build", "go vet", "go test":
		return true
	}
	return false
}

// AuditEntry is one automation decision appended as JSONL to the approval log.
type AuditEntry struct {
	Time     string `json:"time"`
	Mode     string `json:"mode"`
	Tool     string `json:"tool"`
	Decision string `json:"decision"`
	Reason   string `json:"reason"`
	Command  string `json:"command,omitempty"`
}

// AuditLog appends automation decisions to a JSONL file.
type AuditLog struct {
	Path string
	mu   sync.Mutex
}

// DefaultAuditLog returns a log at ~/.createcode/audit/approvals.log, or nil
// when the home directory cannot be resolved (approval still works; only the
// audit trail is lost).
func DefaultAuditLog() *AuditLog {
	if p := strings.TrimSpace(os.Getenv("CREATECODE_APPROVAL_LOG")); p != "" {
		return &AuditLog{Path: p}
	}
	home, err := os.UserHomeDir()
	if err != nil || strings.TrimSpace(home) == "" {
		return nil
	}
	return &AuditLog{Path: filepath.Join(home, ".createcode", "audit", "approvals.log")}
}

// Record appends one entry. Logging failures are returned so a caller can
// decide, but they never change an approval decision.
func (a *AuditLog) Record(e AuditEntry) error {
	if a == nil || strings.TrimSpace(a.Path) == "" {
		return nil
	}
	if e.Time == "" {
		e.Time = time.Now().UTC().Format(time.RFC3339Nano)
	}
	line, err := json.Marshal(e)
	if err != nil {
		return err
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if err := os.MkdirAll(filepath.Dir(a.Path), 0o700); err != nil {
		return err
	}
	f, err := os.OpenFile(a.Path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer f.Close()
	if _, err := f.Write(append(line, '\n')); err != nil {
		return err
	}
	return nil
}

func (a *AuditLog) record(mode Mode, tool string, args json.RawMessage, decision, reason string) {
	_ = a.Record(AuditEntry{
		Mode:     string(mode),
		Tool:     tool,
		Decision: decision,
		Reason:   reason,
		Command:  argCommand(args),
	})
}

// ModeApprover applies an automation Mode on top of a Policy. Deny rules always
// win, including in bypass mode; everything the mode does not automate falls
// through to the policy's normal allow/ask/base handling.
type ModeApprover struct {
	Mode   Mode
	Policy *Policy
	Audit  *AuditLog
	// Risk is the sandbox-mode risk context. Nil makes ModeSandbox behave like
	// ModeAsk.
	Risk *risk.Context
}

// WithMode wraps p so prompts are automated according to mode. The same policy
// remains the delegate for calls the mode does not decide.
func WithMode(p *Policy, mode Mode, audit *AuditLog) *ModeApprover {
	return &ModeApprover{Mode: mode, Policy: p, Audit: audit}
}

// WithRisk sets the sandbox-mode risk context and returns m.
func (m *ModeApprover) WithRisk(c *risk.Context) *ModeApprover {
	if m != nil {
		m.Risk = c
	}
	return m
}

// assess returns the sandbox-mode assessment, and ok=false when sandbox mode
// does not apply to this approver.
func (m *ModeApprover) assess(tool string, args json.RawMessage) (risk.Assessment, bool) {
	if m == nil || m.Mode != ModeSandbox || m.Risk == nil {
		return risk.Assessment{}, false
	}
	return risk.Assess(*m.Risk, tool, args), true
}

// sandboxAuto reports whether a boundary-tier call may skip the prompt. Shell
// commands in an untrusted folder still ask: Restricted Mode never runs
// repository code without a decision, even inside the sandbox.
func (m *ModeApprover) sandboxAuto(tool string, a risk.Assessment) bool {
	if !a.Auto() {
		return false
	}
	if strings.EqualFold(tool, "bash") && m.Policy.Restricted() {
		return false
	}
	return true
}

// Decide mirrors the policy so the agent still short-circuits denies and
// policy allows before ever reaching Approve. In sandbox mode a boundary-tier
// call the policy leaves open returns DecisionSandboxAllow.
func (m *ModeApprover) Decide(tool string, args json.RawMessage) Decision {
	if m == nil || m.Policy == nil {
		return DecisionDefer
	}
	d := m.Policy.Decide(tool, args)
	if d != DecisionDefer {
		return d
	}
	if a, ok := m.assess(tool, args); ok && m.sandboxAuto(tool, a) {
		return DecisionSandboxAllow
	}
	return d
}

func (m *ModeApprover) Approve(ctx context.Context, tool string, args json.RawMessage) (bool, error) {
	return m.ApproveWithReason(ctx, tool, args, "")
}

func (m *ModeApprover) ApproveWithReason(ctx context.Context, tool string, args json.RawMessage, reasonCode string) (bool, error) {
	if m == nil || m.Policy == nil {
		return false, nil
	}
	if m.Policy.DeniedCall(tool, args) {
		m.Audit.record(m.Mode, tool, args, "deny", "deny list")
		return false, nil
	}
	if a, ok := m.assess(tool, args); ok {
		switch {
		case reasonCode == ReasonRepeatedToolCall || reasonCode == ReasonExplicitPolicyAsk:
			// A loop guard or an explicit policy ask always reaches the prompt.
		case m.sandboxAuto(tool, a):
			m.Audit.record(m.Mode, tool, args, "allow", "sandbox boundary")
			return true, nil
		case a.Auto():
			reasonCode = ReasonUntrustedWorkspace
		case a.Reason != risk.ReasonUnknownTool:
			reasonCode = a.Reason.Code()
		}
	}
	switch m.Mode {
	case ModeBypass:
		m.Audit.record(m.Mode, tool, args, "allow", "bypass mode")
		return true, nil
	case ModeClassify:
		if strings.EqualFold(tool, "bash") {
			v := ClassifyCommandRestricted(argCommand(args), m.Policy.DenyCommands(), m.Policy.Restricted())
			if v.Auto {
				m.Audit.record(m.Mode, tool, args, "allow", v.Reason)
				return true, nil
			}
		}
	}
	return m.Policy.ApproveWithReason(ctx, tool, args, reasonCode)
}
