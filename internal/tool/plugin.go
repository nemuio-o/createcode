package tool

import (
	"context"
	"encoding/json"
	"fmt"
	"os/exec"

	"github.com/nemuio-o/createcode/internal/plugin"
)

// PluginTool runs a workspace-configured external command (from
// .createcode/plugins.json) with the model's arguments appended as JSON.
type PluginTool struct {
	WS  *Workspace
	Def plugin.ToolDef
}

func (t PluginTool) Name() string { return t.Def.Name }
func (t PluginTool) Description() string {
	if t.Def.Description != "" {
		return t.Def.Description
	}
	return "plugin tool"
}
func (t PluginTool) RequiresApproval() bool      { return true }
func (t PluginTool) Parameters() json.RawMessage { return json.RawMessage(`{"type":"object"}`) }

func (t PluginTool) Run(ctx context.Context, raw json.RawMessage) (Result, error) {
	if t.Def.Name == "" || t.Def.Command == "" {
		return Result{}, fmt.Errorf("invalid plugin tool definition")
	}
	args := append([]string{}, t.Def.Args...)
	if len(raw) > 0 {
		args = append(args, string(raw))
	}
	cmd := exec.CommandContext(ctx, t.Def.Command, args...)
	cmd.Dir = t.WS.Root
	out, err := cmd.CombinedOutput()
	res := Result{Title: t.Def.Name, Output: string(out)}
	if err != nil {
		res.IsError = true
		res.Output = fmt.Sprintf("%s\n%s", string(out), err)
	}
	return res, nil
}
