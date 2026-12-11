package tool

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/nemuio-o/createcode/internal/rules"
)

// RulesTool returns the per-file project rules that apply to a path, from
// <workspace>/.createcode/rules.json.
type RulesTool struct{ WS *Workspace }

func (RulesTool) Name() string { return "rules" }
func (RulesTool) Description() string {
	return "Show the per-file project rules (from .createcode/rules.json) that apply to a path."
}
func (RulesTool) RequiresApproval() bool { return false }
func (RulesTool) Parameters() json.RawMessage {
	return json.RawMessage(`{"type":"object","properties":{"path":{"type":"string"}},"required":["path"]}`)
}

func (t RulesTool) Run(_ context.Context, raw json.RawMessage) (Result, error) {
	var a struct {
		Path string `json:"path"`
	}
	if err := json.Unmarshal(raw, &a); err != nil {
		return Result{}, err
	}
	if strings.TrimSpace(a.Path) == "" {
		return Result{}, fmt.Errorf("path is required")
	}
	matched := rules.For(rules.Load(t.WS.Root), a.Path)
	if len(matched) == 0 {
		return Result{Title: a.Path, Output: "no file rules"}, nil
	}
	var lines []string
	for _, r := range matched {
		lines = append(lines, fmt.Sprintf("[%s] %s", r.Glob, r.Text))
	}
	return Result{Title: a.Path, Output: strings.Join(lines, "\n")}, nil
}
