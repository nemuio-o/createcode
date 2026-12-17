package tool

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/nemuio-o/createcode/internal/mcp"
)

var ErrOutcomeUnknown = mcp.ErrOutcomeUnknown

type MCPTool struct{ WS *Workspace }

func (MCPTool) Name() string { return "mcp" }
func (MCPTool) Description() string {
	return "List MCP servers/tools, or call one via {server, tool, arguments}. Servers come from .createcode/mcp.json, .mcp.json, ~/.claude.json, claude_desktop_config.json and opencode.json."
}
func (MCPTool) RequiresApproval() bool { return true }
func (MCPTool) Parameters() json.RawMessage {
	return json.RawMessage(`{"type":"object","properties":{"server":{"type":"string"},"tool":{"type":"string"},"arguments":{"type":"object"}}}`)
}

func (t MCPTool) Run(ctx context.Context, raw json.RawMessage) (Result, error) {
	var a struct {
		Server    string          `json:"server"`
		Tool      string          `json:"tool"`
		Arguments json.RawMessage `json:"arguments"`
	}
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &a); err != nil {
			return Result{}, err
		}
	}
	cfg := mcp.Resolve(t.WS.Root).Config
	if len(cfg.Servers) == 0 {
		return Result{Title: "mcp", Output: "(no MCP servers configured)"}, nil
	}

	if strings.TrimSpace(a.Server) == "" {
		var lines []string
		for _, e := range mcp.Entries(cfg) {
			if err := e.Runnable(); err != nil {
				lines = append(lines, fmt.Sprintf("%s: (%v)", e.Name, err))
				continue
			}
			client, err := mcp.Start(ctx, e.Config)
			if err != nil {
				lines = append(lines, fmt.Sprintf("%s: (start failed: %v)", e.Name, err))
				continue
			}
			if err := client.Initialize(); err != nil {
				client.Close()
				lines = append(lines, fmt.Sprintf("%s: (init failed: %v)", e.Name, err))
				continue
			}
			tools, _ := client.ListTools()
			client.Close()
			var toolNames []string
			for _, tl := range tools {
				if e.Config.ToolDisabled(tl.Name) {
					continue
				}
				toolNames = append(toolNames, tl.Name)
			}
			lines = append(lines, fmt.Sprintf("%s: %s", e.Name, strings.Join(toolNames, ", ")))
		}
		return Result{Title: "mcp", Output: strings.Join(lines, "\n")}, nil
	}

	entry, ok := cfg.Lookup(a.Server)
	if !ok {
		return Result{}, fmt.Errorf("unknown MCP server %q", a.Server)
	}
	if err := entry.Runnable(); err != nil {
		return Result{}, err
	}
	if entry.Config.ToolDisabled(a.Tool) {
		return Result{}, fmt.Errorf("MCP tool %q on server %q is disabled", a.Tool, a.Server)
	}
	client, err := mcp.Start(ctx, entry.Config)
	if err != nil {
		return Result{}, err
	}
	defer client.Close()
	if err := client.Initialize(); err != nil {
		return Result{}, err
	}
	out, err := client.CallTool(a.Tool, a.Arguments)
	if err != nil {
		return Result{}, err
	}
	return Result{Title: a.Server + "." + a.Tool, Output: out}, nil
}

var mcpCatalog = mcp.NewCatalog()

func RefreshMCPTools() { mcpCatalog.Invalidate() }

type MCPNativeTool struct {
	WS       *Workspace
	Server   string
	ToolName string
	Native   string
	Schema   json.RawMessage
	Desc     string
	Approval bool
}

func (t MCPNativeTool) Name() string { return t.Native }
func (t MCPNativeTool) Description() string {
	return fmt.Sprintf("%s [MCP: %s]", t.Desc, t.Server)
}
func (t MCPNativeTool) RequiresApproval() bool { return t.Approval }

func (MCPNativeTool) TracksSideEffects() bool { return true }

func (t MCPNativeTool) Parameters() json.RawMessage {
	if len(t.Schema) == 0 {
		return json.RawMessage(`{"type":"object","properties":{}}`)
	}
	return t.Schema
}

func (t MCPNativeTool) Run(ctx context.Context, args json.RawMessage) (Result, error) {
	entry, ok := mcp.Resolve(t.WS.Root).Config.Lookup(t.Server)
	if !ok {
		return Result{}, fmt.Errorf("unknown MCP server %q", t.Server)
	}
	if err := entry.Runnable(); err != nil {
		return Result{}, err
	}
	if entry.Config.ToolDisabled(t.ToolName) {
		return Result{}, fmt.Errorf("MCP tool %q on server %q is disabled", t.ToolName, t.Server)
	}
	sess, err := mcp.Start(ctx, entry.Config)
	if err != nil {
		return Result{}, err
	}
	defer sess.Close()
	if err := sess.Initialize(); err != nil {
		return Result{}, err
	}
	out, err := sess.CallTool(t.ToolName, args)
	if err != nil {
		return Result{}, err
	}
	return Result{Title: t.Server + "." + t.ToolName, Output: out}, nil
}

func RegisterMCPTools(ctx context.Context, ws *Workspace, reg *Registry) (int, map[string]string) {
	tools, errs := mcpCatalog.Snapshot(ctx, mcp.Resolve(ws.Root).Config)
	taken := map[string]bool{}
	for _, name := range reg.Names() {
		taken[name] = true
	}
	n := 0
	for _, info := range tools {
		reg.Add(MCPNativeTool{
			WS:       ws,
			Server:   info.Server,
			ToolName: info.Tool.Name,
			Native:   mcp.DedupeName(info.NativeName, taken),
			Schema:   info.Tool.InputSchema,
			Desc:     info.Tool.Description,
			Approval: info.Approval,
		})
		n++
	}
	return n, errs
}
