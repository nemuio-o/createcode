package parallel

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestIndependentTasksRunRespectingLimit(t *testing.T) {
	tasks := []Task{{ID: "a"}, {ID: "b"}, {ID: "c"}, {ID: "d"}}
	var concurrent, maxSeen int32
	var mu sync.Mutex
	runFn := func(ctx context.Context, id string, h BudgetHandle) (string, int, error) {
		n := atomic.AddInt32(&concurrent, 1)
		mu.Lock()
		if n > maxSeen {
			maxSeen = n
		}
		mu.Unlock()
		time.Sleep(30 * time.Millisecond)
		atomic.AddInt32(&concurrent, -1)
		return id, 0, nil
	}
	results, err := Run(context.Background(), tasks, runFn, Options{MaxConcurrency: 2})
	if err != nil {
		t.Fatal(err)
	}
	if len(results) != 4 {
		t.Fatalf("results = %d", len(results))
	}
	if maxSeen > 2 {
		t.Fatalf("concurrency exceeded limit: %d", maxSeen)
	}
}

func TestDependencyOrder(t *testing.T) {
	var mu sync.Mutex
	order := map[string]int{}
	seq := 0
	runFn := func(ctx context.Context, id string, h BudgetHandle) (string, int, error) {
		mu.Lock()
		order[id] = seq
		seq++
		mu.Unlock()
		time.Sleep(10 * time.Millisecond)
		return id, 0, nil
	}
	tasks := []Task{{ID: "b", Deps: []string{"a"}}, {ID: "a"}}
	if _, err := Run(context.Background(), tasks, runFn, Options{MaxConcurrency: 4}); err != nil {
		t.Fatal(err)
	}
	if order["a"] >= order["b"] {
		t.Fatalf("a should run before b: %v", order)
	}
}

func TestFailedDependencyBlocksDependents(t *testing.T) {
	var ran int32
	runFn := func(ctx context.Context, id string, h BudgetHandle) (string, int, error) {
		atomic.AddInt32(&ran, 1)
		if id == "a" {
			return "", 0, errors.New("boom")
		}
		return id, 0, nil
	}
	results, err := Run(context.Background(), []Task{{ID: "a"}, {ID: "b", Deps: []string{"a"}}}, runFn, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if results["a"].Status != StatusFailed {
		t.Fatalf("a = %s", results["a"].Status)
	}
	if results["b"].Status != StatusBlocked || results["b"].BlockReason != BlockReasonDependency {
		t.Fatalf("b should be blocked by dependency, got %s reason=%q", results["b"].Status, results["b"].BlockReason)
	}
	if atomic.LoadInt32(&ran) != 1 {
		t.Fatalf("dependent ran despite failed dep (ran=%d)", ran)
	}
}

func TestCycleIsRejected(t *testing.T) {
	_, err := Run(context.Background(), []Task{{ID: "a", Deps: []string{"b"}}, {ID: "b", Deps: []string{"a"}}}, func(context.Context, string, BudgetHandle) (string, int, error) {
		return "", 0, nil
	}, Options{})
	if err == nil {
		t.Fatal("expected cycle error")
	}
}

func TestSharedBudgetStopsNewCalls(t *testing.T) {
	tasks := []Task{{ID: "a"}, {ID: "b"}, {ID: "c"}}
	runFn := func(ctx context.Context, id string, h BudgetHandle) (string, int, error) {
		return id, 10, nil
	}
	results, err := Run(context.Background(), tasks, runFn, Options{MaxConcurrency: 1, Budget: NewBudget(20)})
	if err != nil {
		t.Fatal(err)
	}
	if results["a"].Status != StatusDone || results["b"].Status != StatusDone {
		t.Fatalf("a=%s b=%s", results["a"].Status, results["b"].Status)
	}
	if results["c"].Status != StatusBlocked || results["c"].BlockReason != BlockReasonBudget {
		t.Fatalf("c should be blocked by budget, got %s reason=%q", results["c"].Status, results["c"].BlockReason)
	}
}

func TestCancelStopsEverything(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	results, err := Run(ctx, []Task{{ID: "a"}, {ID: "b"}}, func(context.Context, string, BudgetHandle) (string, int, error) {
		return "", 0, nil
	}, Options{})
	if err != nil {
		t.Fatal(err)
	}
	for id, r := range results {
		if r.Status != StatusCancelled {
			t.Fatalf("%s = %s, want cancelled", id, r.Status)
		}
	}
}

func TestBudgetBoundedUnderConcurrency(t *testing.T) {
	// With a per-request reservation, concurrent starts must not exceed the limit
	// by more than the requests already in flight.
	tasks := []Task{{ID: "a"}, {ID: "b"}, {ID: "c"}, {ID: "d"}}
	runFn := func(ctx context.Context, id string, h BudgetHandle) (string, int, error) {
		time.Sleep(20 * time.Millisecond)
		return id, 10, nil
	}
	results, err := Run(context.Background(), tasks, runFn, Options{
		MaxConcurrency: 4,
		Budget:         NewBudget(20),
		ReserveTokens:  10,
	})
	if err != nil {
		t.Fatal(err)
	}
	sum := 0
	done := 0
	for _, r := range results {
		if r.Status == StatusDone {
			done++
			sum += r.Tokens
		}
	}
	if sum > 20 {
		t.Fatalf("budget exceeded under concurrency: %d", sum)
	}
	if done != 2 {
		t.Fatalf("expected exactly 2 tasks to run, got %d", done)
	}
}

// TestBudgetSoftOvershootRange checks the documented guarantee when no
// per-request reservation is set: the overshoot stays within
// MaxConcurrency * (one response's tokens).
func TestBudgetSoftOvershootRange(t *testing.T) {
	const per = 10
	tasks := []Task{{ID: "a"}, {ID: "b"}, {ID: "c"}, {ID: "d"}}
	runFn := func(ctx context.Context, id string, h BudgetHandle) (string, int, error) {
		time.Sleep(10 * time.Millisecond)
		return id, per, nil
	}
	limit, max := 25, 3
	b := NewBudget(limit)
	results, err := Run(context.Background(), tasks, runFn, Options{MaxConcurrency: max, Budget: b})
	if err != nil {
		t.Fatal(err)
	}
	sum := 0
	for _, r := range results {
		if r.Status == StatusDone {
			sum += r.Tokens
		}
	}
	if sum > limit+max*per {
		t.Fatalf("settled usage %d exceeds soft bound %d", sum, limit+max*per)
	}
	if b.Used() != sum {
		t.Fatalf("pool used %d != settled %d", b.Used(), sum)
	}
}

// TestActualUsageExceedsReserve: the reservation is only an estimate; the real
// usage is settled and may exceed the estimate.
func TestActualUsageExceedsReserve(t *testing.T) {
	tasks := []Task{{ID: "a"}, {ID: "b"}}
	runFn := func(ctx context.Context, id string, h BudgetHandle) (string, int, error) {
		time.Sleep(10 * time.Millisecond)
		return id, 60, nil
	}
	b := NewBudget(100)
	results, err := Run(context.Background(), tasks, runFn, Options{MaxConcurrency: 2, Budget: b, ReserveTokens: 10})
	if err != nil {
		t.Fatal(err)
	}
	if results["a"].Status != StatusDone || results["b"].Status != StatusDone {
		t.Fatalf("a=%s b=%s", results["a"].Status, results["b"].Status)
	}
	if b.Used() != 120 {
		t.Fatalf("used = %d, want 120 (actual usage exceeds the 10-token estimate)", b.Used())
	}
}

// TestSharedBudgetLimitsConcurrencyAcrossAgents: with a positive reservation the
// shared pool bounds how many agents can be admitted at once, so two agents
// cannot each spend the whole budget.
func TestSharedBudgetLimitsConcurrencyAcrossAgents(t *testing.T) {
	tasks := []Task{{ID: "a"}, {ID: "b"}, {ID: "c"}, {ID: "d"}}
	runFn := func(ctx context.Context, id string, h BudgetHandle) (string, int, error) {
		// Emulate one API request: reserve for it, then settle its actual usage.
		if !h.Reserve() {
			return id, 0, errors.New("budget refused request")
		}
		time.Sleep(15 * time.Millisecond)
		h.Settle(60, true)
		return id, 60, nil
	}
	b := NewBudget(100)
	results, err := Run(context.Background(), tasks, runFn, Options{MaxConcurrency: 4, Budget: b, ReserveTokens: 60})
	if err != nil {
		t.Fatal(err)
	}
	done := 0
	for _, r := range results {
		if r.Status == StatusDone {
			done++
		}
	}
	if done != 2 {
		t.Fatalf("expected 2 admitted tasks (ceil(100/60)), got %d", done)
	}
	if b.Used() != 120 {
		t.Fatalf("used = %d, want 120", b.Used())
	}
}

// TestBudgetFreedAfterCompletion: a task that is temporarily starved must not be
// permanently blocked; it runs once a running task frees budget.
func TestBudgetFreedAfterCompletion(t *testing.T) {
	tasks := []Task{{ID: "a"}, {ID: "b"}, {ID: "c"}}
	usage := map[string]int{"a": 60, "b": 60, "c": 30}
	runFn := func(ctx context.Context, id string, h BudgetHandle) (string, int, error) {
		time.Sleep(10 * time.Millisecond)
		return id, usage[id], nil
	}
	results, err := Run(context.Background(), tasks, runFn, Options{
		MaxConcurrency: 2,
		Budget:         NewBudget(100),
		ReserveTokens:  100, // only one task fits at a time
	})
	if err != nil {
		t.Fatal(err)
	}
	if results["a"].Status != StatusDone {
		t.Fatalf("a = %s (%v)", results["a"].Status, results["a"].Err)
	}
	if results["b"].Status != StatusDone {
		t.Fatalf("b should run after a frees budget, got %s reason=%q", results["b"].Status, results["b"].BlockReason)
	}
	if results["c"].Status != StatusBlocked || results["c"].BlockReason != BlockReasonBudget {
		t.Fatalf("c should end blocked by budget, got %s reason=%q", results["c"].Status, results["c"].BlockReason)
	}
}

// TestNoReservationLeakOnError: a task that errors must release its reservation
// so later tasks can start.
func TestNoReservationLeakOnError(t *testing.T) {
	tasks := []Task{{ID: "a"}, {ID: "b"}}
	runFn := func(ctx context.Context, id string, h BudgetHandle) (string, int, error) {
		if id == "a" {
			return "", 0, errors.New("boom")
		}
		return id, 0, nil
	}
	b := NewBudget(10)
	results, err := Run(context.Background(), tasks, runFn, Options{MaxConcurrency: 1, Budget: b, ReserveTokens: 10})
	if err != nil {
		t.Fatal(err)
	}
	if results["a"].Status != StatusFailed {
		t.Fatalf("a = %s", results["a"].Status)
	}
	if results["b"].Status != StatusDone {
		t.Fatalf("b = %s (reservation leaked?)", results["b"].Status)
	}
}

// TestUnlimitedBudgetIsUnlimited: a zero or unset limit runs everything.
func TestUnlimitedBudgetIsUnlimited(t *testing.T) {
	tasks := []Task{{ID: "a"}, {ID: "b"}, {ID: "c"}}
	runFn := func(ctx context.Context, id string, h BudgetHandle) (string, int, error) {
		return id, 1_000_000, nil
	}
	for _, b := range []*Budget{NewBudget(0), nil} {
		results, err := Run(context.Background(), tasks, runFn, Options{MaxConcurrency: 2, Budget: b})
		if err != nil {
			t.Fatal(err)
		}
		for _, r := range results {
			if r.Status != StatusDone {
				t.Fatalf("budget %v: %s = %s", b, r.ID, r.Status)
			}
		}
	}
}

// TestOnDoneCalledOncePerStartedTaskOnCancel verifies OnDone fires exactly once
// for each started task on cancellation, and never for tasks that never started.
func TestOnDoneCalledOncePerStartedTaskOnCancel(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	startedCh := make(chan string, 4)
	var mu sync.Mutex
	doneCount := map[string]int{}

	runFn := func(ctx context.Context, id string, h BudgetHandle) (string, int, error) {
		<-ctx.Done()
		return "", 0, ctx.Err()
	}
	go func() {
		// Wait until two tasks are running, then cancel.
		<-startedCh
		<-startedCh
		cancel()
	}()
	results, err := Run(ctx, []Task{{ID: "a"}, {ID: "b"}, {ID: "c"}}, runFn, Options{
		MaxConcurrency: 2,
		OnStart:        func(id string) { startedCh <- id },
		OnDone: func(r Result) {
			mu.Lock()
			doneCount[r.ID]++
			mu.Unlock()
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	cancelled := 0
	for _, r := range results {
		if r.Status == StatusCancelled {
			cancelled++
		}
	}
	if cancelled != 3 {
		t.Fatalf("cancelled = %d, want 3", cancelled)
	}
	mu.Lock()
	defer mu.Unlock()
	started := 0
	for id, n := range doneCount {
		started++
		if n != 1 {
			t.Fatalf("OnDone called %d times for %s, want 1", n, id)
		}
	}
	if started != 2 {
		t.Fatalf("OnDone called for %d tasks, want 2 (only started tasks)", started)
	}
}

func TestCancelWaitsForRunningTasks(t *testing.T) {
	var completed int32
	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		time.Sleep(20 * time.Millisecond)
		cancel()
	}()
	results, err := Run(ctx, []Task{{ID: "a"}, {ID: "b"}}, func(context.Context, string, BudgetHandle) (string, int, error) {
		time.Sleep(80 * time.Millisecond)
		atomic.AddInt32(&completed, 1)
		return "", 0, nil
	}, Options{MaxConcurrency: 2})
	if err != nil {
		t.Fatal(err)
	}
	if atomic.LoadInt32(&completed) != 2 {
		t.Fatalf("Run returned before running tasks finished: completed=%d", completed)
	}
	for id, r := range results {
		if r.Status != StatusCancelled {
			t.Fatalf("%s = %s, want cancelled", id, r.Status)
		}
	}
}

// TestReserveWaitBlocksUntilSettle: a temporary refusal (in-flight reservations
// fill the pool) must wait for another request to settle, then proceed.
func TestReserveWaitBlocksUntilSettle(t *testing.T) {
	b := NewBudget(100)
	b.SetReserve(60)
	b.Reserve() // hold a slot
	b.Settle(50, true)
	b.Reserve() // now used=50, inflight=1, reserve=60 -> busy (50+60 >= 100)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	entered := make(chan struct{})
	done := make(chan error, 1)
	go func() {
		close(entered)
		done <- b.ReserveWait(ctx)
	}()
	<-entered
	select {
	case err := <-done:
		t.Fatalf("ReserveWait returned early instead of waiting: %v", err)
	case <-time.After(50 * time.Millisecond):
	}
	b.Settle(5, true) // frees the pool -> waiter should wake
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("ReserveWait = %v, want nil", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("ReserveWait did not wake after a settle freed the pool")
	}
}

// TestReserveWaitExhausted: once settled usage reaches the limit, ReserveWait
// reports a definitive exhaustion instead of blocking.
func TestReserveWaitExhausted(t *testing.T) {
	b := NewBudget(100)
	b.Reserve()
	b.Settle(100, true)
	if err := b.ReserveWait(context.Background()); !errors.Is(err, ErrBudgetExceeded) {
		t.Fatalf("ReserveWait = %v, want ErrBudgetExceeded", err)
	}
}

// TestReserveWaitCancel: a waiting reservation is released by context cancel.
func TestReserveWaitCancel(t *testing.T) {
	b := NewBudget(100)
	b.SetReserve(60)
	b.Reserve()
	b.Settle(50, true)
	b.Reserve() // busy state for the waiter
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- b.ReserveWait(ctx) }()
	time.Sleep(30 * time.Millisecond)
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("ReserveWait = %v, want context.Canceled", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("ReserveWait did not return after cancel")
	}
}

// TestReserveWaitZeroNeverWaits: with no reservation the budget is soft, so
// ReserveWait never blocks while settled usage is below the limit.
func TestReserveWaitZeroNeverWaits(t *testing.T) {
	b := NewBudget(10)
	b.SetReserve(0)
	b.Reserve() // inflight=1 but reserve=0 -> no waiting
	if err := b.ReserveWait(context.Background()); err != nil {
		t.Fatalf("ReserveWait = %v, want nil", err)
	}
}

// TestRunMultipleRequestsPerTaskShareBudget: a task may issue several requests
// against the shared pool; all are settled and none leak.
func TestRunMultipleRequestsPerTaskShareBudget(t *testing.T) {
	tasks := []Task{{ID: "a"}, {ID: "b"}}
	runFn := func(ctx context.Context, id string, h BudgetHandle) (string, int, error) {
		total := 0
		for i := 0; i < 3; i++ {
			if err := h.ReserveWait(ctx); err != nil {
				return "", total, err
			}
			h.Settle(10, true)
			total += 10
		}
		return id, total, nil
	}
	b := NewBudget(100)
	results, err := Run(context.Background(), tasks, runFn, Options{MaxConcurrency: 2, Budget: b})
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range results {
		if r.Status != StatusDone {
			t.Fatalf("%s = %s (%v)", r.ID, r.Status, r.Err)
		}
	}
	if b.Used() != 60 {
		t.Fatalf("used = %d, want 60", b.Used())
	}
}

// TestRunDefinitiveExhaustionMarksBlockReason: a task that started and then hit
// the settled limit is failed with a machine-readable budget reason.
func TestRunDefinitiveExhaustionMarksBlockReason(t *testing.T) {
	runFn := func(ctx context.Context, id string, h BudgetHandle) (string, int, error) {
		total := 0
		for {
			if err := h.ReserveWait(ctx); err != nil {
				return "", total, err
			}
			h.Settle(30, true)
			total += 30
		}
	}
	b := NewBudget(100)
	results, err := Run(context.Background(), []Task{{ID: "a"}}, runFn, Options{MaxConcurrency: 1, Budget: b})
	if err != nil {
		t.Fatal(err)
	}
	r := results["a"]
	if r.Status != StatusFailed {
		t.Fatalf("status = %s, want failed", r.Status)
	}
	if r.BlockReason != BlockReasonBudget {
		t.Fatalf("block reason = %q, want %q", r.BlockReason, BlockReasonBudget)
	}
	if !errors.Is(r.Err, ErrBudgetExceeded) {
		t.Fatalf("err = %v, want ErrBudgetExceeded", r.Err)
	}
}

// TestReserveWaitRefusesCancelledContext: a cancelled context is refused before
// probing the pool, and no reservation is added.
func TestReserveWaitRefusesCancelledContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	b := NewBudget(100)
	b.SetReserve(100)
	if err := b.ReserveWait(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("ReserveWait = %v, want context.Canceled", err)
	}
	if b.Exhausted() {
		t.Fatal("a cancelled ReserveWait must not add a reservation")
	}
}

// TestReserveWaitUnlimitedRefusesCancelledContext: even an unlimited budget (or
// no budget at all) must not admit a request on a cancelled context.
func TestReserveWaitUnlimitedRefusesCancelledContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	for _, b := range []*Budget{NewBudget(0), nil} {
		if err := b.ReserveWait(ctx); !errors.Is(err, context.Canceled) {
			t.Fatalf("ReserveWait(%v) = %v, want context.Canceled", b, err)
		}
	}
}

// TestHandleReserveWaitRefusesCancelledWithHeldSlot: a handle that already holds
// a reservation must not admit (or re-reserve) on a cancelled context.
func TestHandleReserveWaitRefusesCancelledWithHeldSlot(t *testing.T) {
	pool := NewBudget(100)
	pool.SetReserve(100)
	pool.Reserve() // scheduler pre-reservation
	h := &handle{pool: pool, held: 1}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := h.ReserveWait(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("handle.ReserveWait = %v, want context.Canceled", err)
	}
	if h.held != 1 {
		t.Fatalf("held = %d, want 1 (unchanged)", h.held)
	}
	// Releasing the single held slot must empty the pool: no extra reservation.
	h.Settle(0, true)
	if pool.Exhausted() {
		t.Fatal("pool still exhausted after releasing the one held slot (leak)")
	}
}

// TestReserveWaitCancelDuringWaitDoesNotLeak: cancelling a blocked waiter adds no
// reservation, so a later call can still be admitted.
func TestReserveWaitCancelDuringWaitDoesNotLeak(t *testing.T) {
	b := NewBudget(100)
	b.SetReserve(60)
	b.Reserve()
	b.Settle(50, true)
	b.Reserve() // busy state for the waiter
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- b.ReserveWait(ctx) }()
	time.Sleep(20 * time.Millisecond)
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("ReserveWait = %v, want context.Canceled", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("ReserveWait did not return after cancel")
	}
	b.Settle(5, true) // release the pre-existing reservation
	live, liveCancel := context.WithTimeout(context.Background(), time.Second)
	defer liveCancel()
	if err := b.ReserveWait(live); err != nil {
		t.Fatalf("ReserveWait after cancel = %v, want nil (leaked reservation?)", err)
	}
}

// TestRunCancelledContextStartsNothingAndDoesNotLeak: a cancelled context starts
// no task and leaves no reservation behind.
func TestRunCancelledContextStartsNothingAndDoesNotLeak(t *testing.T) {
	b := NewBudget(100)
	b.SetReserve(100)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	var ran int32
	results, err := Run(ctx, []Task{{ID: "a"}}, func(context.Context, string, BudgetHandle) (string, int, error) {
		atomic.AddInt32(&ran, 1)
		return "", 0, nil
	}, Options{MaxConcurrency: 1, Budget: b, ReserveTokens: 100})
	if err != nil {
		t.Fatal(err)
	}
	if results["a"].Status != StatusCancelled {
		t.Fatalf("a = %s, want cancelled", results["a"].Status)
	}
	if atomic.LoadInt32(&ran) != 0 {
		t.Fatal("runFn ran despite a cancelled context")
	}
	// A fresh run must be able to start (no leaked reservation).
	results2, err := Run(context.Background(), []Task{{ID: "a"}}, func(context.Context, string, BudgetHandle) (string, int, error) {
		return "ok", 0, nil
	}, Options{MaxConcurrency: 1, Budget: b, ReserveTokens: 100})
	if err != nil {
		t.Fatal(err)
	}
	if results2["a"].Status != StatusDone {
		t.Fatalf("fresh run = %s, want done", results2["a"].Status)
	}
}

// TestOnStartCancelDoesNotStartRunFn: cancelling the context from OnStart must
// prevent runFn from running, must not start further tasks, must call OnDone
// exactly once for the started task, and must not leak the pre-reservation.
func TestOnStartCancelDoesNotStartRunFn(t *testing.T) {
	pool := NewBudget(1000)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var ran int32
	var started, done []string
	results, err := Run(ctx, []Task{{ID: "a"}, {ID: "b"}, {ID: "c"}}, func(c context.Context, id string, h BudgetHandle) (string, int, error) {
		atomic.AddInt32(&ran, 1)
		return id, 5, nil
	}, Options{
		MaxConcurrency: 2,
		Budget:         pool,
		ReserveTokens:  1000,
		OnStart: func(id string) {
			started = append(started, id)
			if id == "a" {
				cancel()
			}
		},
		OnDone: func(r Result) { done = append(done, r.ID) },
	})
	if err != nil {
		t.Fatal(err)
	}
	if n := atomic.LoadInt32(&ran); n != 0 {
		t.Fatalf("runFn was called %d times after cancel in OnStart", n)
	}
	if len(started) != 1 || started[0] != "a" {
		t.Fatalf("started = %v, want [a]", started)
	}
	if len(done) != 1 || done[0] != "a" {
		t.Fatalf("OnDone = %v, want exactly [a]", done)
	}
	for _, id := range []string{"a", "b", "c"} {
		if results[id].Status != StatusCancelled {
			t.Fatalf("%s = %s, want cancelled", id, results[id].Status)
		}
	}
	// The pre-reservation for "a" must have been released: a fresh run on the
	// same pool can execute every task.
	results2, err := Run(context.Background(), []Task{{ID: "a"}, {ID: "b"}, {ID: "c"}}, func(c context.Context, id string, h BudgetHandle) (string, int, error) {
		return id, 5, nil
	}, Options{MaxConcurrency: 2, Budget: pool, ReserveTokens: 1000})
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"a", "b", "c"} {
		if results2[id].Status != StatusDone {
			t.Fatalf("fresh run %s = %s, want done (leaked reservation?)", id, results2[id].Status)
		}
	}
}

func TestSettleUnknownFailsClosedFinite(t *testing.T) {
	b := NewBudget(1000)
	b.SetReserve(0)
	b.Reserve()
	b.Settle(0, false) // usage could not be determined
	if !b.Unknown() {
		t.Fatal("budget should be marked unknown")
	}
	if b.Used() != 0 {
		t.Fatalf("unknown usage must not be counted: used=%d", b.Used())
	}
	if err := b.ReserveWait(context.Background()); !errors.Is(err, ErrBudgetUnknown) {
		t.Fatalf("ReserveWait = %v, want ErrBudgetUnknown", err)
	}
	if b.Reserve() {
		t.Fatal("Reserve must fail closed after unknown usage under a finite budget")
	}
	if !b.Exhausted() {
		t.Fatal("Exhausted should be true when usage is unknown")
	}
}

func TestSettleUnknownUnlimitedStillAdmits(t *testing.T) {
	b := NewBudget(0) // unlimited
	b.Reserve()
	b.Settle(0, false)
	if !b.Unknown() {
		t.Fatal("unknown usage must still be recorded for an unlimited budget")
	}
	if err := b.ReserveWait(context.Background()); err != nil {
		t.Fatalf("unlimited ReserveWait = %v, want nil (must not break fallback)", err)
	}
	if b.Used() != 0 {
		t.Fatalf("used = %d, want 0", b.Used())
	}
}

func TestHandleReserveWaitRefusesWhenUnknown(t *testing.T) {
	pool := NewBudget(1000)
	pool.SetReserve(0)
	pool.Reserve()
	pool.Settle(0, false)
	h := &handle{pool: pool}
	if err := h.ReserveWait(context.Background()); !errors.Is(err, ErrBudgetUnknown) {
		t.Fatalf("handle.ReserveWait = %v, want ErrBudgetUnknown", err)
	}
}

func TestRunUnknownUsageBlocksRemainingAsBudgetUnknown(t *testing.T) {
	b := NewBudget(1000)
	var bRan int32
	results, err := Run(context.Background(), []Task{{ID: "a"}, {ID: "b"}}, func(ctx context.Context, id string, h BudgetHandle) (string, int, error) {
		if id == "b" {
			atomic.AddInt32(&bRan, 1)
		}
		if err := h.ReserveWait(ctx); err != nil {
			return "", 0, err
		}
		h.Settle(0, false) // the request consumed an unknown amount
		return "", 0, errors.New("api error")
	}, Options{MaxConcurrency: 1, Budget: b})
	if err != nil {
		t.Fatal(err)
	}
	if results["a"].Status != StatusFailed {
		t.Fatalf("a = %s, want failed", results["a"].Status)
	}
	if results["b"].Status != StatusBlocked || results["b"].BlockReason != BlockReasonBudgetUnknown {
		t.Fatalf("b = %s reason=%q, want blocked/budget-unknown", results["b"].Status, results["b"].BlockReason)
	}
	if atomic.LoadInt32(&bRan) != 0 {
		t.Fatalf("b ran %d times after unknown usage (fail-closed violated)", bRan)
	}
	if !b.Unknown() {
		t.Fatal("budget should be marked unknown")
	}
}

func TestAggregate(t *testing.T) {
	results := map[string]Result{
		"c": {ID: "c", Status: StatusDone, Tokens: 5},
		"a": {ID: "a", Status: StatusFailed, Tokens: 10, BlockReason: BlockReasonBudget},
		"b": {ID: "b", Status: StatusDone, Tokens: 7},
		"d": {ID: "d", Status: StatusBlocked, BlockReason: BlockReasonDependency},
	}
	s := Aggregate(results)
	if s.Total != 4 {
		t.Fatalf("Total = %d, want 4", s.Total)
	}
	if s.TotalTokens != 22 {
		t.Fatalf("TotalTokens = %d, want 22", s.TotalTokens)
	}
	if s.Counts[StatusDone] != 2 || s.Counts[StatusFailed] != 1 || s.Counts[StatusBlocked] != 1 {
		t.Fatalf("Counts = %v", s.Counts)
	}
	want := []string{"a", "b", "c", "d"}
	if len(s.IDs) != len(want) {
		t.Fatalf("IDs = %v, want %v", s.IDs, want)
	}
	for i := range want {
		if s.IDs[i] != want[i] {
			t.Fatalf("IDs = %v, want %v", s.IDs, want)
		}
	}
	empty := Aggregate(nil)
	if empty.Total != 0 || empty.TotalTokens != 0 || len(empty.IDs) != 0 || empty.Counts == nil {
		t.Fatalf("empty Aggregate = %+v", empty)
	}
}
