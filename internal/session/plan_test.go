package session

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nemuio-o/createcode/internal/provider"
)

func openPlanStore(t *testing.T) *Store {
	t.Helper()
	st, err := Open(filepath.Join(t.TempDir(), "plan.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	return st
}

func submitTestPlan(t *testing.T, st *Store, sessionID string) *Plan {
	t.Helper()
	p, err := st.SubmitPlan(context.Background(), sessionID, PlanInput{
		Summary:      "add the gate",
		Steps:        []string{"write the store", "wire the CLI"},
		Files:        []string{"internal/session/plan.go", "cmd/createcode/plan.go"},
		Verification: []string{"go test ./..."},
	}, "agent")
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestSubmitApproveAndSupersedePlan(t *testing.T) {
	st := openPlanStore(t)
	ctx := context.Background()
	sessionID, err := st.CreateProjectSession(ctx, "p", t.TempDir(), "m")
	if err != nil {
		t.Fatal(err)
	}
	if p, err := st.GetPlan(ctx, sessionID); err != nil || p != nil {
		t.Fatalf("empty plan = %+v, err=%v", p, err)
	}
	p := submitTestPlan(t, st, sessionID)
	if p.Version != 1 || p.Status != PlanStatusAwaitingApproval || p.Steps[0] != "write the store" {
		t.Fatalf("submitted plan = %+v", p)
	}
	if len(p.History) != 1 || p.History[0].Decision != PlanDecisionSubmit || p.History[0].Actor != "agent" {
		t.Fatalf("history = %+v", p.History)
	}
	if _, err := st.PlanGate(ctx, sessionID); err == nil {
		t.Fatal("awaiting plan passed the build gate")
	}
	approved, err := st.DecidePlan(ctx, sessionID, PlanDecisionApprove, "looks good", "reviewer")
	if err != nil {
		t.Fatal(err)
	}
	if approved.Status != PlanStatusApproved || approved.DecidedBy != "reviewer" || approved.Comment != "looks good" {
		t.Fatalf("approved plan = %+v", approved)
	}
	if _, err := st.DecidePlan(ctx, sessionID, PlanDecisionApprove, "", "reviewer"); !errors.Is(err, ErrPlanAlreadyApproved) {
		t.Fatalf("double approve err = %v", err)
	}
	if _, err := st.PlanGate(ctx, sessionID); err != nil {
		t.Fatalf("approved plan was blocked: %v", err)
	}
	if err := st.AppendMessages(ctx, sessionID, []provider.Message{{Role: provider.RoleUser, Content: "one more thing"}}); err != nil {
		t.Fatal(err)
	}
	superseded, err := st.GetPlan(ctx, sessionID)
	if err != nil {
		t.Fatal(err)
	}
	if superseded.Status != PlanStatusSuperseded {
		t.Fatalf("status after new message = %s, want superseded", superseded.Status)
	}
	if _, err := st.PlanGate(ctx, sessionID); err == nil {
		t.Fatal("superseded plan passed the build gate")
	}
	events, err := st.PlanEvents(ctx, sessionID, 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(events) != 3 || events[2].Decision != PlanDecisionSupersede || events[2].Actor != "system" {
		t.Fatalf("events = %+v", events)
	}
}

func TestReviseRejectAndResubmit(t *testing.T) {
	st := openPlanStore(t)
	ctx := context.Background()
	sessionID, err := st.CreateProjectSession(ctx, "p", t.TempDir(), "m")
	if err != nil {
		t.Fatal(err)
	}
	p := submitTestPlan(t, st, sessionID)
	revised, err := st.DecidePlan(ctx, sessionID, PlanDecisionRevise, "split step 2", "reviewer")
	if err != nil {
		t.Fatal(err)
	}
	if revised.Version != p.Version+1 || revised.Status != PlanStatusDraft {
		t.Fatalf("revised plan = %+v", revised)
	}
	if _, err := st.DecidePlan(ctx, sessionID, PlanDecisionReject, "", "reviewer"); !errors.Is(err, ErrPlanNotAwaitingApproval) {
		t.Fatalf("reject draft err = %v", err)
	}
	next := submitTestPlan(t, st, sessionID)
	if next.Version != p.Version+2 {
		t.Fatalf("resubmit version = %d, want %d", next.Version, p.Version+2)
	}
	rejected, err := st.DecidePlan(ctx, sessionID, PlanDecisionReject, "not this approach", "reviewer")
	if err != nil {
		t.Fatal(err)
	}
	if rejected.Status != PlanStatusRejected {
		t.Fatalf("rejected plan = %+v", rejected)
	}
	if _, err := st.PlanGate(ctx, sessionID); err == nil || !strings.Contains(err.Error(), "re-submit") {
		t.Fatalf("rejected gate err = %v", err)
	}
	if _, err := st.DecidePlan(ctx, "missing", PlanDecisionApprove, "", "reviewer"); !errors.Is(err, ErrPlanNotFound) {
		t.Fatalf("missing plan err = %v", err)
	}
}

func TestPlanPromptConstraintIsBounded(t *testing.T) {
	p := &Plan{
		Version: 2, Status: PlanStatusApproved, Summary: "summary",
		Steps:        []string{strings.Repeat("step ", 200)},
		Files:        []string{strings.Repeat("file ", 200)},
		Verification: []string{"go test ./..."},
		DecidedBy:    "reviewer",
	}
	got := PlanPromptConstraint(p, 2000)
	if len([]rune(got)) > 2000 {
		t.Fatalf("constraint length = %d runes", len([]rune(got)))
	}
	if !strings.Contains(got, "Approved plan v2") || !strings.Contains(got, "Files:") {
		t.Fatalf("constraint = %q", got)
	}
	if PlanPromptConstraint(&Plan{Status: PlanStatusAwaitingApproval}, 2000) != "" {
		t.Fatal("unapproved plan produced a constraint")
	}
}
