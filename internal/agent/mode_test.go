package agent

import (
	"strings"
	"testing"
)

func TestNormalizeMode(t *testing.T) {
	cases := map[string]string{
		"ask":       ModeAsk,
		"plan":      ModePlan,
		"build":     ModeBuild,
		"architect": ModeArchitect,
		"act":       ModeBuild,
		"code":      ModeBuild,
		"  ACT  ":   ModeBuild,
		"Build":     ModeBuild,
	}
	for in, want := range cases {
		got, err := NormalizeMode(in)
		if err != nil || got != want {
			t.Errorf("NormalizeMode(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	for _, bad := range []string{"", "bogus", "deploy", "ask2"} {
		if _, err := NormalizeMode(bad); err == nil {
			t.Errorf("NormalizeMode(%q) should fail", bad)
		}
	}
}

func TestReadOnly(t *testing.T) {
	for _, m := range []string{ModeAsk, ModePlan, ModeArchitect} {
		if !ReadOnly(m) {
			t.Errorf("ReadOnly(%q) = false, want true", m)
		}
	}
	if ReadOnly(ModeBuild) {
		t.Error("ReadOnly(build) = true, want false")
	}
}

func TestModePrompt(t *testing.T) {
	if ModePrompt(ModeBuild) == "" {
		t.Fatal("build mode should carry the operating principles")
	}
	ask := ModePrompt(ModeAsk)
	plan := ModePrompt(ModePlan)
	architect := ModePrompt(ModeArchitect)
	for mode, prompt := range map[string]string{ModeAsk: ask, ModePlan: plan, ModeArchitect: architect} {
		if prompt == "" || !strings.Contains(prompt, "not editing files here") {
			t.Errorf("ModePrompt(%q) = %q", mode, prompt)
		}
	}
	if !strings.Contains(ask, "Answer questions") || !strings.Contains(ask, "not a change") {
		t.Errorf("ask prompt does not distinguish question answering: %q", ask)
	}
	if !strings.Contains(plan, "implementation plan") || !strings.Contains(plan, "submit_plan") || !strings.Contains(plan, "build mode stays blocked") {
		t.Errorf("plan prompt does not request actionable planning: %q", plan)
	}
	if !strings.Contains(architect, "design") || !strings.Contains(architect, "trade-offs") {
		t.Errorf("architect prompt does not request design trade-offs: %q", architect)
	}
	if ask == plan || plan == architect || ask == architect {
		t.Fatal("read-only modes must have distinct prompts")
	}
}
