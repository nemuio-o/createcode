package run

import (
	"context"
	"testing"
)

func TestSetRunPlanAndProgress(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	runID, _, err := s.Begin(ctx, "ses_1")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.SetRunPlan(ctx, runID, "fix bug", "go test ./...", 3); err != nil {
		t.Fatal(err)
	}
	if err := s.SetRunProgress(ctx, runID, 2, "done"); err != nil {
		t.Fatal(err)
	}
	runs, err := s.ListRuns(ctx, 10)
	if err != nil || len(runs) != 1 {
		t.Fatalf("runs = %+v, err = %v", runs, err)
	}
	r := runs[0]
	if r.Goal != "fix bug" || r.DoneCmd != "go test ./..." || r.MaxTurns != 3 || r.Turns != 2 || r.StopReason != "done" {
		t.Fatalf("run = %+v", r)
	}
}

func TestOwnedPlanAndProgressRejectStaleLease(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	runID, leaseID, err := s.Begin(ctx, "ses_owned")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.SetRunPlanOwned(ctx, runID, leaseID, "goal", "check", 2); err != nil {
		t.Fatal(err)
	}
	if err := s.SetRunProgressOwned(ctx, runID, leaseID, 1, "done"); err != nil {
		t.Fatal(err)
	}
	if err := s.SetRunPlanOwned(ctx, runID, "stale", "stale", "wrong", 9); err == nil {
		t.Fatal("stale lease updated plan")
	}
	if err := s.SetRunProgressOwned(ctx, runID, "stale", 9, "stale"); err == nil {
		t.Fatal("stale lease updated progress")
	}
	r, err := s.GetRun(ctx, runID)
	if err != nil {
		t.Fatal(err)
	}
	if r.Goal != "goal" || r.DoneCmd != "check" || r.MaxTurns != 2 || r.Turns != 1 || r.StopReason != "done" {
		t.Fatalf("run = %+v", r)
	}
}

func TestLiveStoreOnBegin(t *testing.T) {
	s := newStore(t)
	var gotRun, gotSession string
	ls := &LiveStore{Store: s, Reg: NewLiveRegistry(), OnBegin: func(runID, sessionID string) {
		gotRun, gotSession = runID, sessionID
	}}
	id, _, err := ls.Begin(context.Background(), "ses_9")
	if err != nil {
		t.Fatal(err)
	}
	if id == "" || gotRun != id || gotSession != "ses_9" {
		t.Fatalf("OnBegin got (%q,%q), id=%q", gotRun, gotSession, id)
	}
}

func TestLiveStoreOnBeginOwned(t *testing.T) {
	s := newStore(t)
	var gotRun, gotLease, gotSession string
	ls := &LiveStore{Store: s, OnBeginOwned: func(runID, leaseID, sessionID string) {
		gotRun, gotLease, gotSession = runID, leaseID, sessionID
	}}
	id, leaseID, err := ls.Begin(context.Background(), "ses_owned_begin")
	if err != nil {
		t.Fatal(err)
	}
	if id == "" || leaseID == "" || gotRun != id || gotLease != leaseID || gotSession != "ses_owned_begin" {
		t.Fatalf("OnBeginOwned got (%q,%q,%q), want (%q,%q,%q)", gotRun, gotLease, gotSession, id, leaseID, "ses_owned_begin")
	}
}

func TestListIntents(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	runID, _, err := s.Begin(ctx, "ses_a")
	if err != nil {
		t.Fatal(err)
	}
	id1, err := s.Intent(ctx, runID, "ses_a", "bash")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Outcome(ctx, id1, "success"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Intent(ctx, runID, "ses_a", "write"); err != nil {
		t.Fatal(err)
	}

	all, err := s.ListIntents(ctx, "", 10)
	if err != nil || len(all) != 2 {
		t.Fatalf("all = %+v, err = %v", all, err)
	}
	byA, err := s.ListIntents(ctx, "ses_a", 10)
	if err != nil || len(byA) != 2 {
		t.Fatalf("byA = %+v, err = %v", byA, err)
	}
	if byB, err := s.ListIntents(ctx, "ses_b", 10); err != nil || len(byB) != 0 {
		t.Fatalf("byB = %+v, err = %v", byB, err)
	}
	found := false
	for _, it := range all {
		if it.Tool == "bash" && it.Outcome == "success" {
			found = true
		}
	}
	if !found {
		t.Fatalf("bash intent with success outcome not found: %+v", all)
	}
}
