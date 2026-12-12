package approval

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"strings"
)

type Approver interface {
	Approve(ctx context.Context, tool string, args json.RawMessage) (bool, error)
}

type ReasonedApprover interface {
	ApproveWithReason(ctx context.Context, tool string, args json.RawMessage, reasonCode string) (bool, error)
}

const (
	ReasonToolRequiresApproval = "tool_requires_approval"
	ReasonExplicitPolicyAsk    = "policy_explicit_ask"
	ReasonRepeatedToolCall     = "repeated_tool_call"
)

type Auto struct{}

func (Auto) Approve(context.Context, string, json.RawMessage) (bool, error) { return true, nil }

type Deny struct{}

func (Deny) Approve(context.Context, string, json.RawMessage) (bool, error) { return false, nil }

type CLI struct {
	In  io.Reader
	Out io.Writer
	sc  *bufio.Scanner
}

func (c *CLI) Approve(_ context.Context, tool string, args json.RawMessage) (bool, error) {
	if c.sc == nil {
		c.sc = bufio.NewScanner(c.In)
	}
	fmt.Fprintf(c.Out, "allow %s %s? [y/N] ", tool, compact(args))
	if !c.sc.Scan() {
		return false, nil
	}
	switch strings.ToLower(strings.TrimSpace(c.sc.Text())) {
	case "y", "yes":
		return true, nil
	default:
		return false, nil
	}
}

func compact(args json.RawMessage) string {
	s := string(args)
	if len(s) > 200 {
		s = s[:200] + "..."
	}
	return s
}
