package run

import (
	"context"
	"sync"
	"testing"
	"time"
)

func TestAdoptPendingRun(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	id, err := s.AdmitRun(ctx, "ses_1", "p", "plan", "", "", "", "")
	if err != nil {
		t.Fatal(err)
	}
	lease, err := s.Adopt(ctx, id)
	if err != nil || lease == "" {
		t.Fatalf("adopt = %q, %v", lease, err)
	}
	r, _ := s.GetRun(ctx, id)
	if r.Status != StatusRunning {
		t.Fatalf("status = %s, want running", r.Status)
	}
	var n int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM process_lease WHERE run_id=?`, id).Scan(&n); err != nil || n != 1 {
		t.Fatalf("leases = %d, err = %v", n, err)
	}

	if _, err := s.Adopt(ctx, id); err == nil {
		t.Fatal("re-adopt of a running run should error")
	}
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM process_lease WHERE run_id=?`, id).Scan(&n); err != nil || n != 1 {
		t.Fatalf("leases after re-adopt = %d, err = %v", n, err)
	}
	if _, err := s.Adopt(ctx, "run_missing"); err == nil {
		t.Fatal("adopt of missing run should error")
	}
}

func TestConcurrentAdoptOnlyOneWorker(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	id, err := s.AdmitRun(ctx, "ses_1", "p", "plan", "", "", "", "")
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	var mu sync.Mutex
	successes := 0
	for range 2 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := s.Adopt(ctx, id); err == nil {
				mu.Lock()
				successes++
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	if successes != 1 {
		t.Fatalf("concurrent adopts succeeded %d times, want 1", successes)
	}
}

func TestReconcileRecoversStalePending(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	id, err := s.AdmitRun(ctx, "ses_1", "p", "plan", "", "", "", "")
	if err != nil {
		t.Fatal(err)
	}

	if n, _, err := s.Reconcile(ctx, time.Now().UnixMilli()); err != nil || n != 0 {
		t.Fatalf("fresh reconcile = %d, %v", n, err)
	}

	future := time.Now().UnixMilli() + pendingTTLms + 1
	n, _, err := s.Reconcile(ctx, future)
	if err != nil || n != 1 {
		t.Fatalf("stale reconcile = %d, %v", n, err)
	}
	r, _ := s.GetRun(ctx, id)
	if r.Status != StatusInterrupted {
		t.Fatalf("status = %s, want interrupted_unknown", r.Status)
	}
}

func TestAdoptKeepsTheSessionOfALiveRun(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	id, err := s.AdmitRun(ctx, "ses_1", "p", "build", "", "", "", "")
	if err != nil {
		t.Fatal(err)
	}
	live := &LiveStore{Store: s, Reg: NewLiveRegistry(), Cancel: func() {}}
	if _, err := live.Adopt(ctx, id); err != nil {
		t.Fatal(err)
	}
	if got := live.Reg.Active()[id]; got != "ses_1" {
		t.Fatalf("session of the live run = %q", got)
	}
}
