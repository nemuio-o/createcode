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

type Mode string

const (
	ModeSandbox Mode = "sandbox"

	ModeAsk Mode = "ask"

	ModeClassify Mode = "classify"

	ModeBypass Mode = "bypass"
)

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

const ReasonUntrustedWorkspace = "risk_untrusted_workspace"

func ModeFromEnv(yolo bool) Mode {
	if yolo {
		return ModeBypass
	}
	return ParseMode(os.Getenv("CREATECODE_APPROVAL_MODE"))
}

type Verdict struct {
	Auto   bool
	Reason string
}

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

func ClassifyCommand(cmd string, denyCMDs []string) Verdict {
	return ClassifyCommandRestricted(cmd, denyCMDs, false)
}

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

type AuditEntry struct {
	Time     string `json:"time"`
	Mode     string `json:"mode"`
	Tool     string `json:"tool"`
	Decision string `json:"decision"`
	Reason   string `json:"reason"`
	Command  string `json:"command,omitempty"`
}

type AuditLog struct {
	Path string
	mu   sync.Mutex
}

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

type ModeApprover struct {
	Mode   Mode
	Policy *Policy
	Audit  *AuditLog

	Risk *risk.Context
}

func WithMode(p *Policy, mode Mode, audit *AuditLog) *ModeApprover {
	return &ModeApprover{Mode: mode, Policy: p, Audit: audit}
}

func (m *ModeApprover) WithRisk(c *risk.Context) *ModeApprover {
	if m != nil {
		m.Risk = c
	}
	return m
}

func (m *ModeApprover) assess(tool string, args json.RawMessage) (risk.Assessment, bool) {
	if m == nil || m.Mode != ModeSandbox || m.Risk == nil {
		return risk.Assessment{}, false
	}
	return risk.Assess(*m.Risk, tool, args), true
}

func (m *ModeApprover) sandboxAuto(tool string, a risk.Assessment) bool {
	if !a.Auto() {
		return false
	}
	if strings.EqualFold(tool, "bash") && m.Policy.Restricted() {
		return false
	}
	return true
}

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
