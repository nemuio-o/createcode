package main

import (
	"strings"
	"testing"

	"github.com/nemuio-o/createcode/internal/agentdef"
	"github.com/nemuio-o/createcode/internal/config"
	"github.com/nemuio-o/createcode/internal/provider"
	"github.com/nemuio-o/createcode/internal/tool"
)

func TestSubAgentSetupDefaults(t *testing.T) {
	isolateHome(t)
	dir := t.TempDir()
	ws, err := tool.NewWorkspace(dir)
	if err != nil {
		t.Fatal(err)
	}
	opts, prompt := subAgentSetup(config.Config{Model: "base"}, ws, tool.TaskRequest{Prompt: "do it"})
	if opts.Model != "base" || prompt != "do it" || len(opts.History) != 0 {
		t.Fatalf("opts.Model=%q prompt=%q history=%d", opts.Model, prompt, len(opts.History))
	}
	if _, ok := opts.Registry.Get("read"); !ok {
		t.Fatalf("read missing from %v", opts.Registry.Names())
	}
	if _, ok := opts.Registry.Get("write"); ok {
		t.Fatal("sub-agent must stay read-only by default")
	}
}

func TestSubAgentSetupPersona(t *testing.T) {
	isolateHome(t)
	dir := t.TempDir()
	writeAgentFile(t, dir, "auditor", "---\nmodel: persona-model\ntools: read, grep\n---\nYou audit changes.")
	ws, err := tool.NewWorkspace(dir)
	if err != nil {
		t.Fatal(err)
	}
	def, err := agentdef.Resolve(dir, "auditor")
	if err != nil {
		t.Fatal(err)
	}
	opts, prompt := subAgentSetup(config.Config{Model: "base"}, ws, tool.TaskRequest{Prompt: "inspect", Agent: "auditor", Persona: &def})
	if opts.Model != "persona-model" || opts.System != "You audit changes." {
		t.Fatalf("persona not applied: %+v", opts)
	}
	if prompt != "inspect" || len(opts.History) != 0 {
		t.Fatalf("prompt=%q history=%d", prompt, len(opts.History))
	}
	names := opts.Registry.Names()
	if len(names) != 2 || names[0] != "grep" || names[1] != "read" {
		t.Fatalf("allowlist = %v", names)
	}
}

func TestSubAgentSetupHonorsSafePersonaModes(t *testing.T) {
	isolateHome(t)
	dir := t.TempDir()
	ws, err := tool.NewWorkspace(dir)
	if err != nil {
		t.Fatal(err)
	}

	planDef := agentdef.Def{Name: "planner", Mode: "plan"}
	plan, _ := subAgentSetup(config.Config{}, ws, tool.TaskRequest{Prompt: "plan", Persona: &planDef})
	if _, ok := plan.Registry.Get("plan_write"); !ok {
		t.Fatalf("plan persona lacks bounded plan writer: %v", plan.Registry.Names())
	}
	if _, ok := plan.Registry.Get("write"); ok {
		t.Fatal("plan persona must not expose code writer")
	}
	if _, ok := plan.Registry.Get("submit_plan"); ok {
		t.Fatal("delegated plan persona must return its plan to the parent, not use a session sink it does not have")
	}
	if !strings.Contains(plan.System, "Return the plan directly to the parent") {
		t.Fatalf("plan persona must be told how to return its result: %q", plan.System)
	}

	buildDef := agentdef.Def{Name: "builder", Mode: "build"}
	build, _ := subAgentSetup(config.Config{}, ws, tool.TaskRequest{Prompt: "implement", Persona: &buildDef})
	if _, ok := build.Registry.Get("write"); ok {
		t.Fatal("delegated build persona must remain read-only without approval wiring")
	}
	if !strings.Contains(build.System, "restricted to read-only tools") {
		t.Fatalf("build persona must be told about its enforced tool boundary: %q", build.System)
	}
}

func TestSubAgentSetupContextModes(t *testing.T) {
	isolateHome(t)
	dir := t.TempDir()
	ws, err := tool.NewWorkspace(dir)
	if err != nil {
		t.Fatal(err)
	}
	history := []provider.Message{
		{Role: provider.RoleUser, Content: "earlier question"},
		{Role: provider.RoleAssistant, Content: "earlier answer"},
	}
	fork, prompt := subAgentSetup(config.Config{}, ws, tool.TaskRequest{Prompt: "do it", Context: tool.ContextFork, History: history})
	if len(fork.History) != 2 || prompt != "do it" {
		t.Fatalf("fork history=%d prompt=%q", len(fork.History), prompt)
	}
	ref, prompt := subAgentSetup(config.Config{}, ws, tool.TaskRequest{Prompt: "do it", Context: tool.ContextReference, History: history})
	if len(ref.History) != 0 {
		t.Fatalf("reference must not seed history: %d", len(ref.History))
	}
	for _, want := range []string{"earlier question", "earlier answer", "Delegated task:", "do it"} {
		if !strings.Contains(prompt, want) {
			t.Fatalf("reference prompt missing %q: %q", want, prompt)
		}
	}
}
