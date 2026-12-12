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

type RegistryOptions struct {
	WS   *tool.Workspace
	Mode string

	Ctx context.Context

	MCP bool

	TaskRunner func(ctx context.Context, req tool.TaskRequest) (string, error)

	ParentHistory func() []provider.Message

	ContextMessages int

	PlanSink func([]tool.PlanStep) error

	SubmitPlanSink func(tool.PlanSubmission) (int, error)

	ExtraTools []tool.Tool

	SearchProvider search.Provider
}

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
