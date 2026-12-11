package run

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"
	"time"

	_ "modernc.org/sqlite"
)

func newStore(t *testing.T) *Store {
	t.Helper()
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "run.db"))
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(`PRAGMA busy_timeout = 5000`); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	s, err := New(db)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestBeginIntentFinish(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	runID, leaseID, err := s.Begin(ctx, "ses_1")
	if err != nil {
		t.Fatal(err)
	}
	if runID == "" || leaseID == "" {
		t.Fatal("expected run and lease ids")
	}
	intentID, err := s.Intent(ctx, runID, "ses_1", "write")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Outcome(ctx, intentID, "success"); err != nil {
		t.Fatal(err)
	}
	if err := s.Finish(ctx, runID, "completed"); err != nil {
		t.Fatal(err)
	}
	runs, intents, err := s.Reconcile(ctx, time.Now().UnixMilli())
	if err != nil {
		t.Fatal(err)
	}
	if runs != 0 || intents != 0 {
		t.Fatalf("completed run should not be reconciled: runs=%d intents=%d", runs, intents)
	}
}

func TestFinishOwnedRequiresCurrentLease(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	runID, leaseID, err := s.Begin(ctx, "ses_1")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.FinishOwned(ctx, runID, "lease_stale", StatusCompleted); err == nil {
		t.Fatal("stale lease finished the run")
	}
	r, err := s.GetRun(ctx, runID)
	if err != nil || r.Status != StatusRunning {
		t.Fatalf("run after stale finish = %+v, err=%v", r, err)
	}
	if err := s.FinishOwned(ctx, runID, leaseID, StatusCompleted); err != nil {
		t.Fatal(err)
	}
	r, err = s.GetRun(ctx, runID)
	if err != nil || r.Status != StatusCompleted {
		t.Fatalf("run after owned finish = %+v, err=%v", r, err)
	}
}

func TestOwnedWritesRequireCurrentLease(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	runID, leaseID, err := s.Begin(ctx, "ses_1")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.IntentOwned(ctx, runID, "lease_stale", "ses_1", "write"); err == nil {
		t.Fatal("stale lease created an intent")
	}
	intentID, err := s.IntentOwned(ctx, runID, leaseID, "ses_1", "write")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.OutcomeOwned(ctx, runID, "lease_stale", intentID, "success"); err == nil {
		t.Fatal("stale lease recorded an outcome")
	}
	intents, err := s.ListIntentsByRun(ctx, runID, 10)
	if err != nil || len(intents) != 1 || intents[0].Outcome != "" {
		t.Fatalf("intent after stale outcome = %+v, err=%v", intents, err)
	}
	if err := s.SetRunResponseOwned(ctx, runID, "lease_stale", "stale"); err == nil {
		t.Fatal("stale lease recorded a response")
	}
	if err := s.SetRunResponseOwned(ctx, runID, leaseID, "ok"); err != nil {
		t.Fatal(err)
	}
	r, err := s.GetRun(ctx, runID)
	if err != nil || r.Response != "ok" {
		t.Fatalf("run response = %+v, err=%v", r, err)
	}
}

func TestRecoveryLeavesOwnedIntentUnknownWithoutReplay(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	runID, leaseID, err := s.Begin(ctx, "ses_1")
	if err != nil {
		t.Fatal(err)
	}
	intentID, err := s.IntentOwned(ctx, runID, leaseID, "ses_1", "write")
	if err != nil {
		t.Fatal(err)
	}

	future := time.Now().UnixMilli() + defaultLeaseMs + 1
	runs, intents, err := s.Reconcile(ctx, future)
	if err != nil || runs != 1 || intents != 1 {
		t.Fatalf("reconcile = runs %d intents %d err=%v", runs, intents, err)
	}
	unknown, err := s.ListUnknown(ctx)
	if err != nil || len(unknown) != 1 || len(unknown[0].Tools) != 1 || unknown[0].Tools[0] != "write" {
		t.Fatalf("unknown recovery = %+v err=%v", unknown, err)
	}
	if err := s.OutcomeOwned(ctx, runID, leaseID, intentID, "success"); err == nil {
		t.Fatal("stale worker recorded an outcome after recovery")
	}
	if err := s.FinishOwned(ctx, runID, leaseID, StatusCompleted); err == nil {
		t.Fatal("stale worker finished a recovered run")
	}
	runs, intents, err = s.Reconcile(ctx, future+1)
	if err != nil || runs != 0 || intents != 0 {
		t.Fatalf("second reconcile = runs %d intents %d err=%v", runs, intents, err)
	}
}

func TestReconcileMarksExpiredAsUnknown(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	runID, _, err := s.Begin(ctx, "ses_1")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Intent(ctx, runID, "ses_1", "bash"); err != nil {
		t.Fatal(err)
	}
	future := time.Now().UnixMilli() + 24*3600*1000
	runs, intents, err := s.Reconcile(ctx, future)
	if err != nil {
		t.Fatal(err)
	}
	if runs != 1 || intents != 1 {
		t.Fatalf("reconcile: runs=%d intents=%d", runs, intents)
	}
	list, err := s.ListUnknown(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 || len(list[0].Tools) != 1 || list[0].Tools[0] != "bash" {
		t.Fatalf("unknown = %+v", list)
	}
}

func TestReconcileLeavesLiveLease(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	if _, _, err := s.Begin(ctx, "ses_1"); err != nil {
		t.Fatal(err)
	}
	runs, _, err := s.Reconcile(ctx, time.Now().UnixMilli())
	if err != nil || runs != 0 {
		t.Fatalf("live lease should not be reconciled: runs=%d err=%v", runs, err)
	}
}

func TestJobEnqueueClaimFinish(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()

	id, err := s.EnqueueJob(ctx, "ses_1", "do it", "plan", "")
	if err != nil {
		t.Fatal(err)
	}
	jobs, err := s.ListJobs(ctx, JobQueued)
	if err != nil || len(jobs) != 1 || jobs[0].ID != id {
		t.Fatalf("queued jobs = %+v, err = %v", jobs, err)
	}

	claimed, err := s.ClaimJob(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if claimed == nil || claimed.ID != id || claimed.Status != JobRunning {
		t.Fatalf("claimed = %+v", claimed)
	}
	// Nothing left queued: a second claim returns nil.
	if again, err := s.ClaimJob(ctx); err != nil || again != nil {
		t.Fatalf("second claim = %+v, err = %v", again, err)
	}

	if err := s.FinishJob(ctx, id, JobDone, ""); err != nil {
		t.Fatal(err)
	}
	done, err := s.ListJobs(ctx, JobDone)
	if err != nil || len(done) != 1 || done[0].Status != JobDone {
		t.Fatalf("done jobs = %+v, err = %v", done, err)
	}
}

func TestClaimJobByID(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	a, _ := s.EnqueueJob(ctx, "s", "a", "plan", "")
	b, _ := s.EnqueueJob(ctx, "s", "b", "plan", "")
	got, err := s.ClaimJobByID(ctx, b)
	if err != nil || got == nil || got.ID != b {
		t.Fatalf("claim by id = %+v, err = %v", got, err)
	}
	// a is still queued and claimable by the generic claim.
	got, err = s.ClaimJob(ctx)
	if err != nil || got == nil || got.ID != a {
		t.Fatalf("claim = %+v, err = %v", got, err)
	}
}

func TestLiveRegistry(t *testing.T) {
	r := NewLiveRegistry()
	ctx, cancel := context.WithCancel(context.Background())
	r.Add("run_1", "ses_1", cancel)

	if _, ok := r.Active()["run_1"]; !ok {
		t.Fatal("run_1 should be active")
	}
	if !r.Cancel("run_1") {
		t.Fatal("Cancel should find run_1")
	}
	if ctx.Err() == nil {
		t.Fatal("Cancel should have cancelled the context")
	}
	if !r.CancelBySession("ses_1") {
		t.Fatal("CancelBySession should find ses_1")
	}
	r.Remove("run_1")
	if r.Cancel("run_1") {
		t.Fatal("Cancel must not find a removed run")
	}
	if _, ok := r.Active()["run_1"]; ok {
		t.Fatal("run_1 should no longer be active")
	}
	if r.CancelBySession("ses_1") {
		t.Fatal("session mapping must be removed with the run")
	}
}

func TestJobCWDPreserved(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	id, err := s.EnqueueJob(ctx, "ses_1", "p", "plan", "/work/dir")
	if err != nil {
		t.Fatal(err)
	}
	jobs, err := s.ListJobs(ctx, "")
	if err != nil || len(jobs) != 1 || jobs[0].CWD != "/work/dir" {
		t.Fatalf("cwd not stored: %+v, err = %v", jobs, err)
	}
	claimed, err := s.ClaimJob(ctx)
	if err != nil || claimed == nil || claimed.CWD != "/work/dir" || claimed.ID != id {
		t.Fatalf("claimed = %+v, err = %v", claimed, err)
	}
}

func TestFailStaleRunningJobs(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	id, err := s.EnqueueJob(ctx, "ses_1", "p", "plan", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.ClaimJob(ctx); err != nil {
		t.Fatal(err)
	}
	// A claim held by this process is protected by its lease.
	if n, err := s.FailStaleRunningJobs(ctx); err != nil || n != 0 {
		t.Fatalf("live lease failed = %d, err = %v", n, err)
	}
	if _, err := s.db.ExecContext(ctx, `UPDATE process_lease SET expires_at=0 WHERE run_id=?`, id); err != nil {
		t.Fatal(err)
	}
	n, err := s.FailStaleRunningJobs(ctx)
	if err != nil || n != 1 {
		t.Fatalf("failed = %d, err = %v", n, err)
	}
	jobs, err := s.ListJobs(ctx, JobFailed)
	if err != nil || len(jobs) != 1 || jobs[0].ID != id || jobs[0].Error != "interrupted" {
		t.Fatalf("jobs = %+v, err = %v", jobs, err)
	}
	// Nothing left running: a second pass is a no-op.
	if n, err := s.FailStaleRunningJobs(ctx); err != nil || n != 0 {
		t.Fatalf("second pass = %d, err = %v", n, err)
	}
}

func TestFinishRecordsCancelled(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	runID, _, err := s.Begin(ctx, "ses_1")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Finish(ctx, runID, StatusCancelled); err != nil {
		t.Fatal(err)
	}
	runs, err := s.ListRuns(ctx, 10)
	if err != nil || len(runs) != 1 || runs[0].Status != StatusCancelled {
		t.Fatalf("runs = %+v, err = %v", runs, err)
	}
	// A cancelled run is terminal: Reconcile must not rewrite it.
	n, _, err := s.Reconcile(ctx, time.Now().UnixMilli())
	if err != nil || n != 0 {
		t.Fatalf("reconcile touched a cancelled run: n=%d err=%v", n, err)
	}
}

func TestListRunsBySession(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	for _, ses := range []string{"ses_a", "ses_b", "ses_a"} {
		if _, _, err := s.Begin(ctx, ses); err != nil {
			t.Fatal(err)
		}
	}
	if all, err := s.ListRuns(ctx, 10); err != nil || len(all) != 3 {
		t.Fatalf("all = %d, err = %v", len(all), err)
	}
	a, err := s.ListRunsBySession(ctx, "ses_a", 1)
	if err != nil || len(a) != 1 || a[0].SessionID != "ses_a" {
		t.Fatalf("bySession(a) = %+v, err = %v", a, err)
	}
	b, err := s.ListRunsBySession(ctx, "ses_b", 10)
	if err != nil || len(b) != 1 || b[0].SessionID != "ses_b" {
		t.Fatalf("bySession(b) = %+v, err = %v", b, err)
	}
}
