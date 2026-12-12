package tool

import "github.com/nemuio-o/createcode/internal/search"

func DefaultRegistry(ws *Workspace) *Registry {
	return DefaultRegistryWith(ws, nil)
}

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

	tools = append(tools, desktopTools(ws)...)
	tools = append(tools, extra...)
	return NewRegistry(tools...)
}

func ReadOnlyRegistry(ws *Workspace) *Registry {
	tools := []Tool{ReadTool{ws}, GlobTool{ws}, GrepTool{ws}, TreeTool{ws}, SkillTool{ws}, RulesTool{ws}, SecurityTool{ws}, DepsTool{ws}, WebFetchTool{WS: ws}, LSPTool{ws}, AskTool{WS: ws}, WaitChildrenTool{}, KnowledgeSearchTool{WS: ws}}
	if p := searchProvider(); p != nil {
		tools = append(tools, SearchTool{WS: ws, Provider: p})
	}
	return NewRegistry(tools...)
}

func ReadOnlyRegistryWith(ws *Workspace, _ []Tool) *Registry { return ReadOnlyRegistry(ws) }

func PlanRegistry(ws *Workspace) *Registry {
	return PlanRegistryWith(ws, nil)
}

func PlanRegistryWith(ws *Workspace, extra []Tool) *Registry {
	r := ReadOnlyRegistryWith(ws, extra)
	r.Add(PlanWriteTool{WS: ws})
	r.Add(SubmitPlanTool{})
	return r
}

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
