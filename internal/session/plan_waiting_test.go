package session

import (
	"context"
	"testing"
)

func TestListWaitingPlansFollowsTheNewestPlanOfEachVisibleThread(t *testing.T) {
	st := openPlanStore(t)
	ctx := context.Background()
	open := func(title string) string {
		t.Helper()
		id, err := st.CreateProjectSession(ctx, title, t.TempDir(), "m")
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	waiting := func() map[string]WaitingPlan {
		t.Helper()
		items, err := st.ListWaitingPlans(ctx, 0)
		if err != nil {
			t.Fatal(err)
		}
		out := map[string]WaitingPlan{}
		for _, item := range items {
			out[item.Session] = item
		}
		return out
	}
	if items, err := st.ListWaitingPlans(ctx, 0); err != nil || items == nil || len(items) != 0 {
		t.Fatalf("no plans = %+v, err=%v; want an empty list", items, err)
	}

	first, approved, revised, archived, trashed := open("first"), open("approved"), open("revised"), open("archived"), open("trashed")
	for _, id := range []string{first, approved, revised, archived, trashed} {
		submitTestPlan(t, st, id)
	}
	if got := waiting(); len(got) != 5 || got[first].Summary != "add the gate" || got[first].Steps != 2 || got[first].Version != 1 || got[first].CreatedAt == 0 {
		t.Fatalf("submitted plans = %+v", got)
	}

	if _, err := st.DecidePlan(ctx, approved, PlanDecisionApprove, "", "user"); err != nil {
		t.Fatal(err)
	}
	if _, err := st.DecidePlan(ctx, revised, PlanDecisionRevise, "again", "user"); err != nil {
		t.Fatal(err)
	}
	if err := st.SetArchived(ctx, archived, true); err != nil {
		t.Fatal(err)
	}
	if _, err := st.db.ExecContext(ctx, `INSERT INTO trashed_sessions(session_id,trashed_at) VALUES(?,1)`, trashed); err != nil {
		t.Fatal(err)
	}
	if got := waiting(); len(got) != 1 || got[first].Session != first {
		t.Fatalf("after deciding, archiving and trashing = %+v; want only %s", got, first)
	}

	submitTestPlan(t, st, revised)
	if got := waiting(); len(got) != 2 || got[revised].Version < 2 {
		t.Fatalf("after a new version = %+v", got)
	}
}
