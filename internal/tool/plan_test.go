package tool

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"
)

func TestUpdatePlanValid(t *testing.T) {
	var got []PlanStep
	calls := 0
	tl := PlanTool{Sink: func(steps []PlanStep) error {
		calls++
		got = steps
		return nil
	}}
	res, err := tl.Run(context.Background(), json.RawMessage(`{"steps":[
		{"step":"  read code  ","status":"completed"},
		{"step":"write tool","status":"in_progress"},
		{"step":" test ","status":"pending"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	if calls != 1 {
		t.Fatalf("sink calls = %d, want 1", calls)
	}
	want := []PlanStep{
		{Step: "read code", Status: "completed"},
		{Step: "write tool", Status: "in_progress"},
		{Step: "test", Status: "pending"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("sink got %#v, want %#v", got, want)
	}
	if res.Title != "plan" {
		t.Fatalf("title = %q, want plan", res.Title)
	}
	for _, line := range []string{"[x] read code", "[>] write tool", "[ ] test", "1 completed, 1 in progress, 1 pending"} {
		if !strings.Contains(res.Output, line) {
			t.Fatalf("output missing %q: %q", line, res.Output)
		}
	}
}

func TestUpdatePlanRejects(t *testing.T) {
	tooMany := make([]string, maxPlanSteps+1)
	for i := range tooMany {
		tooMany[i] = fmt.Sprintf(`{"step":"s%d","status":"pending"}`, i)
	}
	longText := strings.Repeat("あ", maxPlanStepRunes+1)
	cases := []struct {
		name      string
		args      string
		wantIndex int
		want      string
	}{
		{"empty args", ``, -1, "requires steps"},
		{"blank args", "   ", -1, "requires steps"},
		{"empty steps", `{"steps":[]}`, -1, "at least one step"},
		{"too many steps", `{"steps":[` + strings.Join(tooMany, ",") + `]}`, -1, "at most 50"},
		{"empty text", `{"steps":[{"step":"ok","status":"pending"},{"step":"   ","status":"pending"}]}`, 1, "text is empty"},
		{"text too long", `{"steps":[{"step":"` + longText + `","status":"pending"}]}`, 0, "exceeds 500"},
		{"unknown status", `{"steps":[{"step":"ok","status":"pending"},{"step":"ok","status":"done"}]}`, 1, "unknown status"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			sunk := false
			tl := PlanTool{Sink: func([]PlanStep) error {
				sunk = true
				return nil
			}}
			_, err := tl.Run(context.Background(), json.RawMessage(tc.args))
			if err == nil {
				t.Fatal("expected an error")
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error %q does not contain %q", err, tc.want)
			}
			if tc.wantIndex >= 0 && !strings.Contains(err.Error(), fmt.Sprintf("steps[%d]", tc.wantIndex)) {
				t.Fatalf("error %q does not name index %d", err, tc.wantIndex)
			}
			if sunk {
				t.Fatal("sink must not be called on invalid input")
			}
		})
	}
}

func TestUpdatePlanNilSink(t *testing.T) {
	res, err := (PlanTool{}).Run(context.Background(), json.RawMessage(`{"steps":[{"step":"only","status":"pending"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(res.Output, "[ ] only") {
		t.Fatalf("unexpected output: %q", res.Output)
	}
}

func TestUpdatePlanSinkError(t *testing.T) {
	sentinel := errors.New("store unavailable")
	_, err := (PlanTool{Sink: func([]PlanStep) error { return sentinel }}).Run(
		context.Background(), json.RawMessage(`{"steps":[{"step":"x","status":"pending"}]}`))
	if !errors.Is(err, sentinel) {
		t.Fatalf("err = %v, want %v", err, sentinel)
	}
}
