package tool

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"unicode/utf8"
)

const (
	maxSubmitPlanSteps        = 50
	maxSubmitPlanItems        = 200
	maxSubmitPlanItemRunes    = 500
	maxSubmitPlanSummaryRunes = 2000
)

// PlanSubmission is the structured plan the model submits for approval.
type PlanSubmission struct {
	Summary      string
	Steps        []string
	Files        []string
	Verification []string
}

// SubmitPlanTool records a plan for explicit user approval during plan mode.
// The sink persists it in the session plan store; without a sink the tool still
// validates and reports the plan.
type SubmitPlanTool struct {
	Sink func(PlanSubmission) (int, error)
}

func (SubmitPlanTool) Name() string { return "submit_plan" }
func (SubmitPlanTool) Description() string {
	return "Submit the contract plan for explicit user approval: {summary, steps[], files[], verification[]}. Use this in plan mode when the plan is ready; build mode will not run until the user approves it. Once approved, files[] is the edit scope: editing any other file stops for approval. List directories (\"src/\") or globs (\"docs/*.md\") when the exact files are not known yet."
}
func (SubmitPlanTool) RequiresApproval() bool  { return false }
func (SubmitPlanTool) TracksSideEffects() bool { return false }
func (SubmitPlanTool) Parameters() json.RawMessage {
	return json.RawMessage(`{"type":"object","properties":{"summary":{"type":"string","description":"one-paragraph plan summary"},"steps":{"type":"array","items":{"type":"string"}},"files":{"type":"array","items":{"type":"string"}},"verification":{"type":"array","items":{"type":"string"}}},"required":["summary","steps","files","verification"]}`)
}

func (t SubmitPlanTool) Run(_ context.Context, raw json.RawMessage) (Result, error) {
	var a struct {
		Summary      string   `json:"summary"`
		Steps        []string `json:"steps"`
		Files        []string `json:"files"`
		Verification []string `json:"verification"`
	}
	if len(strings.TrimSpace(string(raw))) == 0 {
		return Result{}, fmt.Errorf("submit_plan requires summary, steps, files, and verification")
	}
	if err := json.Unmarshal(raw, &a); err != nil {
		return Result{}, err
	}
	summary := strings.TrimSpace(a.Summary)
	if summary == "" {
		return Result{}, fmt.Errorf("submit_plan: summary is required")
	}
	if utf8.RuneCountInString(summary) > maxSubmitPlanSummaryRunes {
		return Result{}, fmt.Errorf("submit_plan: summary exceeds %d characters", maxSubmitPlanSummaryRunes)
	}
	steps, err := validatePlanItems("steps", a.Steps, maxSubmitPlanSteps, true)
	if err != nil {
		return Result{}, err
	}
	files, err := validatePlanItems("files", a.Files, maxSubmitPlanItems, false)
	if err != nil {
		return Result{}, err
	}
	verification, err := validatePlanItems("verification", a.Verification, maxSubmitPlanItems, false)
	if err != nil {
		return Result{}, err
	}
	sub := PlanSubmission{Summary: summary, Steps: steps, Files: files, Verification: verification}
	version := 0
	if t.Sink != nil {
		version, err = t.Sink(sub)
		if err != nil {
			return Result{}, err
		}
	}
	var b strings.Builder
	if version > 0 {
		fmt.Fprintf(&b, "plan v%d submitted for approval\n", version)
	} else {
		b.WriteString("plan submitted for approval\n")
	}
	fmt.Fprintf(&b, "summary: %s\n", summary)
	fmt.Fprintf(&b, "steps: %d, files: %d, verification: %d\n", len(steps), len(files), len(verification))
	b.WriteString("Build mode stays blocked until the user approves this plan.")
	return Result{Title: "submit_plan", Output: b.String()}, nil
}

func validatePlanItems(name string, values []string, limit int, requireOne bool) ([]string, error) {
	if len(values) > limit {
		return nil, fmt.Errorf("submit_plan: %s accepts at most %d items, got %d", name, limit, len(values))
	}
	out := make([]string, 0, len(values))
	seen := map[string]bool{}
	for i, value := range values {
		value = strings.TrimSpace(value)
		if value == "" {
			return nil, fmt.Errorf("submit_plan: %s[%d] is empty", name, i)
		}
		if utf8.RuneCountInString(value) > maxSubmitPlanItemRunes {
			return nil, fmt.Errorf("submit_plan: %s[%d] exceeds %d characters", name, i, maxSubmitPlanItemRunes)
		}
		if seen[value] {
			continue
		}
		seen[value] = true
		out = append(out, value)
	}
	if requireOne && len(out) == 0 {
		return nil, fmt.Errorf("submit_plan: %s needs at least one item", name)
	}
	return out, nil
}
