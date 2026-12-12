package tool

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

func TestSubmitPlanValidatesAndPersists(t *testing.T) {
	var got PlanSubmission
	version := 0
	tool := SubmitPlanTool{Sink: func(sub PlanSubmission) (int, error) {
		got = sub
		version = 3
		return version, nil
	}}
	raw, _ := json.Marshal(map[string]any{
		"summary":      "add a gate",
		"steps":        []string{"store it", "wire it"},
		"files":        []string{"a.go"},
		"verification": []string{"go test ./..."},
	})
	res, err := tool.Run(context.Background(), raw)
	if err != nil {
		t.Fatal(err)
	}
	if got.Summary != "add a gate" || len(got.Steps) != 2 || got.Steps[0] != "store it" {
		t.Fatalf("submission = %+v", got)
	}
	if !strings.Contains(res.Output, "plan v3 submitted") {
		t.Fatalf("output = %q", res.Output)
	}
}

func TestSubmitPlanRejectsInvalidInput(t *testing.T) {
	cases := []string{
		`{}`,
		`{"summary":"x","steps":[]}`,
		`{"summary":"x","steps":[""]}`,
		`{"summary":"x","steps":["a","a"],"files":[""]}`,
	}
	for _, raw := range cases {
		if _, err := (SubmitPlanTool{}).Run(context.Background(), json.RawMessage(raw)); err == nil {
			t.Fatalf("%s was accepted", raw)
		}
	}
}

func TestPlanRegistryExposesSubmitPlanOnlyInPlanMode(t *testing.T) {
	ws := mustWS(t)
	if _, ok := PlanRegistry(ws).Get("submit_plan"); !ok {
		t.Fatalf("submit_plan missing from plan registry: %v", PlanRegistry(ws).Names())
	}
	if _, ok := ReadOnlyRegistry(ws).Get("submit_plan"); ok {
		t.Fatal("ask/architect registry exposed submit_plan")
	}
	if _, ok := DefaultRegistry(ws).Get("submit_plan"); ok {
		t.Fatal("build registry exposed submit_plan")
	}
}
