package core

import (
	"context"
	"time"

	"github.com/nemuio-o/createcode/internal/agent"
	"github.com/nemuio-o/createcode/internal/plugin"
	"github.com/nemuio-o/createcode/internal/provider"
	"github.com/nemuio-o/createcode/internal/search"
	"github.com/nemuio-o/createcode/internal/tool"
)

// RegistryOptions configures the tool registry shared by the CLI and serve
// paths.
type RegistryOptions struct {
	WS   *tool.Workspace
	Mode string
	// Ctx bounds MCP tool discovery when MCP is enabled.
	Ctx context.Context
	// MCP exposes each MCP server tool directly to the agent.
	MCP bool
	// TaskRunner backs the sub-agent task tool; nil omits it.
	TaskRunner func(ctx context.Context, req tool.TaskRequest) (string, error)
	// ParentHistory supplies the conversation reference/fork context.
	ParentHistory func() []provider.Message
	// ContextMessages caps the copied parent messages (0 uses the default).
	ContextMessages int
	// PlanSink persists the agent's live plan checklist; nil drops it.
	PlanSink func([]tool.PlanStep) error
	// SubmitPlanSink persists a submitted plan and returns its version.
	SubmitPlanSink func(tool.PlanSubmission) (int, error)
	// ExtraTools are user-configured tools appended to the built-in set.
	ExtraTools []tool.Tool
	// SearchProvider overrides the env-based search provider when non-nil.
	SearchProvider search.Provider
}

// BuildRegistry builds the standard tool registry: the workspace defaults, the
// sub-agent task tool (when a runner is given) and workspace plugin tools, then
// swaps in the read-only registry for read-only modes. The plugin and read-only
// rules live here so the two run paths cannot diverge.
func BuildRegistry(opts RegistryOptions) *tool.Registry {
	registry := tool.DefaultRegistryWith(opts.WS, opts.ExtraTools)
	addSearchProvider(registry, opts)
	if opts.TaskRunner != nil {
		registry.Add(&tool.TaskTool{
			WS:              opts.WS,
			Runner:          opts.TaskRunner,
			ParentHistory:   opts.ParentHistory,
			ContextMessages: opts.ContextMessages,
		})
	}
	for _, def := range plugin.LoadForRun(opts.WS.Root).Tools {
		if _, exists := registry.Get(def.Name); !exists {
			registry.Add(tool.PluginTool{WS: opts.WS, Def: def})
		}
	}
	if agent.ReadOnly(opts.Mode) {
		if opts.Mode == agent.ModePlan {
			registry = tool.PlanRegistryWithSink(opts.WS, nil, opts.SubmitPlanSink)
		} else {
			registry = tool.ReadOnlyRegistry(opts.WS)
		}
		addSearchProvider(registry, opts)
		registry.Add(&tool.PlanTool{Sink: opts.PlanSink})
	} else {
		registry.Add(&tool.PlanTool{Sink: opts.PlanSink})
		if opts.MCP {
			ctx := opts.Ctx
			if ctx == nil {
				ctx = context.Background()
			}
			ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
			tool.RegisterMCPTools(ctx, opts.WS, registry)
			cancel()
		}
	}
	return registry
}

func addSearchProvider(registry *tool.Registry, opts RegistryOptions) {
	if opts.SearchProvider == nil {
		return
	}
	registry.Add(&tool.SearchTool{WS: opts.WS, Provider: opts.SearchProvider})
}
