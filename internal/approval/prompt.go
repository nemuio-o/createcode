package approval

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"strings"
)

// PromptApprover asks the operator to allow a tool call, with a persistent
// "always this tool" choice. It is safe to use while the CLI is in cooked mode.
type PromptApprover struct {
	In       io.Reader
	Out      io.Writer
	Always   map[string]bool
	OnAlways func(tool string) error
	sc       *bufio.Scanner
}

// Approve implements Approver.
func (p *PromptApprover) Approve(ctx context.Context, tool string, args json.RawMessage) (bool, error) {
	return p.ask(tool, args, "")
}

// ApproveWithReason implements ReasonedApprover.
func (p *PromptApprover) ApproveWithReason(ctx context.Context, tool string, args json.RawMessage, reason string) (bool, error) {
	return p.ask(tool, args, reason)
}

func (p *PromptApprover) ask(tool string, args json.RawMessage, reason string) (bool, error) {
	if p.Always == nil {
		p.Always = map[string]bool{}
	}
	if p.Always[tool] {
		return true, nil
	}
	if p.sc == nil {
		p.sc = bufio.NewScanner(p.In)
	}
	fmt.Fprintln(p.Out)
	fmt.Fprintln(p.Out, "  ╭─ approval required ───────────────────────────")
	fmt.Fprintf(p.Out, "  │ tool  %s\n", tool)
	if strings.TrimSpace(reason) != "" {
		fmt.Fprintf(p.Out, "  │ why   %s\n", oneLine(reason, 160))
	}
	if detail := compact(args); strings.TrimSpace(detail) != "" && detail != "null" {
		fmt.Fprintf(p.Out, "  │ args  %s\n", oneLine(detail, 200))
	}
	fmt.Fprintln(p.Out, "  ╰───────────────────────────────────────────────")
	fmt.Fprint(p.Out, "  [y] allow once   [a] always   [n] deny\n  choice › ")
	if !p.sc.Scan() {
		return false, nil
	}
	switch strings.ToLower(strings.TrimSpace(p.sc.Text())) {
	case "y", "yes":
		return true, nil
	case "a", "always":
		p.Always[tool] = true
		if p.OnAlways != nil {
			if err := p.OnAlways(tool); err != nil {
				fmt.Fprintf(p.Out, "  warning: could not persist the allow rule: %v\n", err)
			}
		}
		return true, nil
	default:
		return false, nil
	}
}

func oneLine(s string, max int) string {
	s = strings.Join(strings.Fields(s), " ")
	runes := []rune(s)
	if len(runes) > max {
		return string(runes[:max]) + "…"
	}
	return s
}
