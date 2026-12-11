package tool

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"unicode/utf8"
)

const (
	maxPlanSteps     = 50
	maxPlanStepRunes = 500
	planPending      = "pending"
	planInProgress   = "in_progress"
	planCompleted    = "completed"
)

// PlanStep is one item in the model-facing plan.
type PlanStep struct {
	Step   string `json:"step"`
	Status string `json:"status"`
}

// PlanTool records the agent's plan. The sink persists it; a nil sink still
// returns the rendered checklist.
type PlanTool struct {
	Sink func(steps []PlanStep) error
}

func (PlanTool) Name() string { return "update_plan" }
func (PlanTool) Description() string {
	return "Record or update the advisory task checklist as {steps:[{step,status}]}. status is pending, in_progress, or completed. It only shows progress: it approves nothing and limits nothing. Use submit_plan (plan mode) for a contract plan that needs the user's approval."
}
func (PlanTool) RequiresApproval() bool { return false }
func (PlanTool) Parameters() json.RawMessage {
	return json.RawMessage(`{"type":"object","properties":{"steps":{"type":"array","items":{"type":"object","properties":{"step":{"type":"string"},"status":{"type":"string"}},"required":["step","status"]}}},"required":["steps"]}`)
}

func (t PlanTool) Run(_ context.Context, raw json.RawMessage) (Result, error) {
	if len(strings.TrimSpace(string(raw))) == 0 {
		return Result{}, fmt.Errorf("update_plan requires steps")
	}
	var a struct {
		Steps []PlanStep `json:"steps"`
	}
	if err := json.Unmarshal(raw, &a); err != nil {
		return Result{}, err
	}
	if len(a.Steps) == 0 {
		return Result{}, fmt.Errorf("update_plan requires at least one step")
	}
	if len(a.Steps) > maxPlanSteps {
		return Result{}, fmt.Errorf("update_plan accepts at most %d steps, got %d", maxPlanSteps, len(a.Steps))
	}
	steps := make([]PlanStep, len(a.Steps))
	for i, s := range a.Steps {
		text := strings.TrimSpace(s.Step)
		if text == "" {
			return Result{}, fmt.Errorf("steps[%d]: text is empty", i)
		}
		if utf8.RuneCountInString(text) > maxPlanStepRunes {
			return Result{}, fmt.Errorf("steps[%d]: text exceeds %d characters", i, maxPlanStepRunes)
		}
		status := strings.TrimSpace(s.Status)
		switch status {
		case planPending, planInProgress, planCompleted:
		default:
			return Result{}, fmt.Errorf("steps[%d]: unknown status %q (want %s, %s, or %s)", i, s.Status, planPending, planInProgress, planCompleted)
		}
		steps[i] = PlanStep{Step: text, Status: status}
	}
	if t.Sink != nil {
		if err := t.Sink(steps); err != nil {
			return Result{}, err
		}
	}
	return Result{Title: "plan", Output: formatPlan(steps)}, nil
}

func formatPlan(steps []PlanStep) string {
	var b strings.Builder
	counts := map[string]int{}
	for _, s := range steps {
		marker := "[ ]"
		switch s.Status {
		case planCompleted:
			marker = "[x]"
		case planInProgress:
			marker = "[>]"
		}
		counts[s.Status]++
		fmt.Fprintf(&b, "%s %s\n", marker, s.Step)
	}
	fmt.Fprintf(&b, "%d completed, %d in progress, %d pending", counts[planCompleted], counts[planInProgress], counts[planPending])
	return b.String()
}
