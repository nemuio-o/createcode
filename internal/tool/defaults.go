package tool

import "github.com/nemuio-o/createcode/internal/search"

// DefaultRegistry returns the standard (build) tool set bound to a workspace.
func DefaultRegistry(ws *Workspace) *Registry {
	return DefaultRegistryWith(ws, nil)
}

// DefaultRegistryWith is DefaultRegistry plus configured tools. Extra tools are
// appended after the built-ins so they cannot shadow them by accident.
func DefaultRegistryWith(ws *Workspace, extra []Tool) *Registry {
	tools := []Tool{
		ReadTool{ws},
		WriteTool{ws},
		EditTool{ws},
		ReplaceTool{ws},
		MoveTool{ws},
		CopyTool{ws},
		RefactorTool{ws},
		GlobTool{ws},
		GrepTool{ws},
		TreeTool{ws},
		BashTool{ws},
		RemoteExecTool{WS: ws},
		VerifyTool{ws},
		SkillTool{ws},
		RulesTool{ws},
		MCPTool{ws},
		BrowserTool{ws},
		BrowserControlTool{WS: ws},
		WebFetchTool{WS: ws},
		SecurityTool{ws},
		VoiceTool{ws},
		DepsTool{ws},
		ReviewTool{ws},
		NotifyTool{ws},
		LSPTool{ws},
		AskTool{WS: ws},
		WaitChildrenTool{},
		BackgroundJobsTool{WS: ws},
		KnowledgeSearchTool{WS: ws},
		NotebookTool{ws},
		CFLogsTool{WS: ws},
		D1QueryTool{WS: ws},
	}
	if p := searchProvider(); p != nil {
		tools = append(tools, SearchTool{WS: ws, Provider: p})
	}
	// The desktop tool is off unless settings enable it and name allowed apps.
	tools = append(tools, desktopTools(ws)...)
	tools = append(tools, extra...)
	return NewRegistry(tools...)
}

// ReadOnlyRegistry returns only the curated non-mutating tools for Ask, Plan,
// and Architect modes. User-configured and plugin tools are excluded because
// their effects cannot be assumed to be read-only.
func ReadOnlyRegistry(ws *Workspace) *Registry {
	tools := []Tool{ReadTool{ws}, GlobTool{ws}, GrepTool{ws}, TreeTool{ws}, SkillTool{ws}, RulesTool{ws}, SecurityTool{ws}, DepsTool{ws}, WebFetchTool{WS: ws}, LSPTool{ws}, AskTool{WS: ws}, WaitChildrenTool{}, KnowledgeSearchTool{WS: ws}}
	if p := searchProvider(); p != nil {
		tools = append(tools, SearchTool{WS: ws, Provider: p})
	}
	return NewRegistry(tools...)
}

// ReadOnlyRegistryWith keeps the former internal call shape but ignores
// configured tools, whose effects cannot be assumed to be read-only.
func ReadOnlyRegistryWith(ws *Workspace, _ []Tool) *Registry { return ReadOnlyRegistry(ws) }

// PlanRegistry returns the read-only tool set plus plan_write, so plan mode can
// record Markdown plans and notes without gaining code-edit tools.
func PlanRegistry(ws *Workspace) *Registry {
	return PlanRegistryWith(ws, nil)
}

// PlanRegistryWith is PlanRegistry plus configured tools.
func PlanRegistryWith(ws *Workspace, extra []Tool) *Registry {
	r := ReadOnlyRegistryWith(ws, extra)
	r.Add(PlanWriteTool{WS: ws})
	r.Add(SubmitPlanTool{})
	return r
}

// PlanRegistryWithSink is PlanRegistryWith with a persistence sink for
// submit_plan, so the submitted plan lands in the session plan store.
func PlanRegistryWithSink(ws *Workspace, extra []Tool, sink func(PlanSubmission) (int, error)) *Registry {
	r := PlanRegistryWith(ws, extra)
	if sink != nil {
		r.Add(SubmitPlanTool{Sink: sink})
	}
	return r
}

func searchProvider() search.Provider {
	p, err := search.FromEnv()
	if err != nil {
		return nil
	}
	return p
}
