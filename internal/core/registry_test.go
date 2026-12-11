package core

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/nemuio-o/createcode/internal/agent"
	"github.com/nemuio-o/createcode/internal/search"
	"github.com/nemuio-o/createcode/internal/tool"
)

type stubTool struct{ name string }

func (s stubTool) Name() string                { return s.name }
func (s stubTool) Description() string         { return "stub" }
func (s stubTool) Parameters() json.RawMessage { return json.RawMessage(`{"type":"object"}`) }
func (s stubTool) RequiresApproval() bool      { return false }
func (s stubTool) Run(context.Context, json.RawMessage) (tool.Result, error) {
	return tool.Result{}, nil
}

type stubProvider struct{ name string }

func (s stubProvider) Name() string { return s.name }
func (s stubProvider) Search(context.Context, string, int) ([]search.Result, error) {
	return nil, nil
}

func TestBuildRegistryAddsConfiguredTools(t *testing.T) {
	ws, err := tool.NewWorkspace(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	reg := BuildRegistry(RegistryOptions{
		WS:             ws,
		Mode:           agent.ModeBuild,
		ExtraTools:     []tool.Tool{stubTool{name: "custom_tool"}},
		SearchProvider: stubProvider{name: "custom-search"},
	})
	if _, ok := reg.Get("custom_tool"); !ok {
		t.Fatalf("build: configured tool missing: %v", reg.Names())
	}
	got, ok := reg.Get("websearch")
	if !ok {
		t.Fatal("build: websearch missing")
	}
	st, ok := got.(*tool.SearchTool)
	if !ok || st.Provider == nil || st.Provider.Name() != "custom-search" {
		t.Fatalf("build: websearch provider = %#v", got)
	}
}

func TestReadOnlyModesExcludeConfiguredToolsWithUnknownEffects(t *testing.T) {
	ws, err := tool.NewWorkspace(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, mode := range []string{agent.ModeAsk, agent.ModePlan, agent.ModeArchitect} {
		t.Run(mode, func(t *testing.T) {
			reg := BuildRegistry(RegistryOptions{WS: ws, Mode: mode, ExtraTools: []tool.Tool{stubTool{name: "configured_http"}}})
			for _, name := range []string{"write", "edit", "move", "copy", "bash", "configured_http"} {
				if _, ok := reg.Get(name); ok {
					t.Errorf("%s mode exposed mutating or unclassified tool %q", mode, name)
				}
			}
			if _, ok := reg.Get("update_plan"); !ok {
				t.Errorf("%s mode is missing the plan tool", mode)
			}
		})
	}
}

func TestBuildRegistryWithoutOptionsKeepsDefaults(t *testing.T) {
	ws, err := tool.NewWorkspace(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	reg := BuildRegistry(RegistryOptions{WS: ws, Mode: agent.ModeBuild})
	if _, ok := reg.Get("read"); !ok {
		t.Fatalf("default tools missing: %v", reg.Names())
	}
}

func TestBuildRegistryPlanModeAddsMarkdownWriter(t *testing.T) {
	ws, err := tool.NewWorkspace(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	plan := BuildRegistry(RegistryOptions{WS: ws, Mode: agent.ModePlan})
	if _, ok := plan.Get("plan_write"); !ok {
		t.Fatalf("plan_write missing from plan mode: %v", plan.Names())
	}
	if _, ok := plan.Get("write"); ok {
		t.Fatalf("plan mode must not expose write: %v", plan.Names())
	}
	ask := BuildRegistry(RegistryOptions{WS: ws, Mode: agent.ModeAsk})
	if _, ok := ask.Get("plan_write"); ok {
		t.Fatalf("ask mode must not expose plan_write: %v", ask.Names())
	}
	build := BuildRegistry(RegistryOptions{WS: ws, Mode: agent.ModeBuild})
	if _, ok := build.Get("plan_write"); ok {
		t.Fatalf("build mode should use write rather than plan_write: %v", build.Names())
	}
}
