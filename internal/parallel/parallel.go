// Package parallel runs a task DAG with bounded concurrency, a shared token
// budget, dependency ordering, cancellation and failure isolation.
package parallel

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"sync"
	"time"

	"github.com/nemuio-o/createcode/internal/taskgraph"
)

type Task = taskgraph.Task

type Status string

const (
	StatusDone      Status = "done"
	StatusFailed    Status = "failed"
	StatusBlocked   Status = "blocked"
	StatusCancelled Status = "cancelled"
)

// BlockReason is a machine-readable reason a task ended up blocked.
type BlockReason string

const (
	BlockReasonNone          BlockReason = ""
	BlockReasonDependency    BlockReason = "dependency"
	BlockReasonBudget        BlockReason = "budget"
	BlockReasonBudgetUnknown BlockReason = "budget-unknown"
)

type Result struct {
	ID          string
	Status      Status
	BlockReason BlockReason
	Output      string
	Tokens      int
	Err         error
	Duration    time.Duration
}

// Budget is a shared, thread-safe token budget. The unit of accounting is one
// API request: a caller calls Reserve before sending a request and Settle with
// the actual tokens once the response (or error) is known. A limit of 0 or less
// means unlimited.
//
// Guarantee: no request is admitted once used+inflight*reserve has reached the
// limit. Because a request's cost is unknown until its response, the settled
// usage may exceed the limit by the tokens of the requests that were already in
// flight when the limit was reached. With a positive reserve R the number of
// concurrently admitted requests is bounded by ceil(limit/R); with R=0 admission
// depends only on settled usage, so the overshoot is bounded only by the number
// of concurrently running requests times one response's tokens (a soft target).
// ErrBudgetExceeded is returned when the settled usage has reached the limit, so
// no new request can ever be admitted (as opposed to a temporary refusal caused
// by in-flight reservations, which is waited out).
var ErrBudgetExceeded = errors.New("shared token budget exceeded")

// ErrBudgetUnknown is returned when a request's usage could not be determined
// (API error or missing response) while a finite budget is in effect. Because
// the true cost is unknown, the budget fails closed: no further request is
// admitted for this run. It is distinct from ErrBudgetExceeded so callers can
// report budget uncertainty rather than a definite overrun.
var ErrBudgetUnknown = errors.New("shared token budget: usage unknown, refusing new requests")

type Budget struct {
	mu       sync.Mutex
	limit    int
	reserve  int
	used     int
	inflight int
	unknown  bool
	notify   chan struct{}
}

func NewBudget(limit int) *Budget { return &Budget{limit: limit, notify: make(chan struct{})} }

// notifyLocked wakes callers blocked in ReserveWait after a state change that
// may free capacity. The caller must hold b.mu.
func (b *Budget) notifyLocked() {
	if b.notify != nil {
		close(b.notify)
	}
	b.notify = make(chan struct{})
}

// SetReserve sets the per-request admission estimate (negative is clamped to 0).
func (b *Budget) SetReserve(n int) {
	if b == nil {
		return
	}
	if n < 0 {
		n = 0
	}
	b.mu.Lock()
	b.reserve = n
	b.notifyLocked()
	b.mu.Unlock()
}

// Reserve admits one API request, returning false when the pool is exhausted or
// (under a finite limit) when a previous request's usage could not be determined.
func (b *Budget) Reserve() bool {
	if b == nil {
		return true
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.limit <= 0 {
		b.inflight++
		return true
	}
	if b.unknown {
		return false
	}
	if b.used+b.inflight*b.reserve >= b.limit {
		return false
	}
	b.inflight++
	return true
}

// Settle settles one reserved request. known reports whether the actual usage is
// known: when false the tokens are not counted as usage, the pool is marked as
// having incomplete usage, and (for a finite limit) it fails closed. The actual
// cumulative usage stays separate from that uncertainty — no estimate is ever
// added to it.
func (b *Budget) Settle(tokens int, known bool) {
	if b == nil {
		return
	}
	if tokens < 0 {
		tokens = 0
	}
	b.mu.Lock()
	if b.inflight > 0 {
		b.inflight--
	}
	if known {
		b.used += tokens
	} else {
		b.unknown = true
	}
	b.notifyLocked()
	b.mu.Unlock()
}

// Unknown reports whether any request's usage could not be determined.
func (b *Budget) Unknown() bool {
	if b == nil {
		return false
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.unknown
}

// ReserveWait admits one API request, blocking while in-flight reservations
// temporarily fill the pool. It returns nil when admitted, ErrBudgetExceeded when
// the settled usage has reached the limit, ErrBudgetUnknown when a finite budget
// has seen an unknown-usage request, or ctx.Err() otherwise. A cancelled context
// is always refused — even when the limit is non-positive (unlimited) — and a
// refused call never adds a reservation.
func (b *Budget) ReserveWait(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if b == nil {
		return nil
	}
	for {
		b.mu.Lock()
		if b.limit > 0 && b.unknown {
			b.mu.Unlock()
			return ErrBudgetUnknown
		}
		if b.limit <= 0 {
			b.inflight++
			b.mu.Unlock()
			return nil
		}
		if b.used >= b.limit {
			b.mu.Unlock()
			return ErrBudgetExceeded
		}
		if b.used+b.inflight*b.reserve < b.limit {
			b.inflight++
			b.mu.Unlock()
			return nil
		}
		if b.notify == nil {
			b.notify = make(chan struct{})
		}
		ch := b.notify
		b.mu.Unlock()
		select {
		case <-ch:
		case <-ctx.Done():
			return ctx.Err()
		}
		// Re-check the context (and the budget, at the loop top) after waking.
		if err := ctx.Err(); err != nil {
			return err
		}
	}
}

// Exhausted reports whether no request could be admitted right now.
func (b *Budget) Exhausted() bool {
	if b == nil {
		return false
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.limit <= 0 {
		return false
	}
	return b.unknown || b.used+b.inflight*b.reserve >= b.limit
}

// Used returns the settled token usage.
func (b *Budget) Used() int {
	if b == nil {
		return 0
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.used
}

// BudgetHandle is the per-task view of a shared Budget. It is passed to runFn so
// the scheduler can reserve a slot at launch (Reserve, non-blocking) and a
// running agent can reserve before each API request (ReserveWait, blocking) and
// settle the actual usage afterwards (Settle).
type BudgetHandle interface {
	Reserve() bool
	ReserveWait(ctx context.Context) error
	Settle(tokens int, known bool)
}

// handle implements BudgetHandle for a single task. It is used by one goroutine.
type handle struct {
	pool *Budget
	held int
}

func (h *handle) Reserve() bool {
	if h == nil {
		return true
	}
	if h.held > 0 {
		return true
	}
	if h.pool.Reserve() {
		h.held = 1
		return true
	}
	return false
}

// ReserveWait admits a request: it refuses a cancelled context before touching
// the held slot, reuses the scheduler's pre-reserved slot if one is held, and
// otherwise waits on the shared pool. A refused call adds no reservation; a slot
// that is already held is released by Run's completion handling.
func (h *handle) ReserveWait(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if h == nil {
		return nil
	}
	if h.held > 0 {
		return nil
	}
	if err := h.pool.ReserveWait(ctx); err != nil {
		return err
	}
	h.held = 1
	return nil
}

func (h *handle) Settle(tokens int, known bool) {
	if h == nil || h.held == 0 {
		return
	}
	h.pool.Settle(tokens, known)
	h.held = 0
}

// RunFn runs one task, returning its output and the tokens it used. The budget
// handle is non-nil only when a shared budget is configured.
type RunFn func(ctx context.Context, id string, budget BudgetHandle) (string, int, error)

type Options struct {
	MaxConcurrency int // default 2
	Budget         *Budget
	ReserveTokens  int // per-request admission estimate (0 = soft)
	OnStart        func(id string)
	OnDone         func(Result)
	// Claims maps a task id to resources it needs exclusively. Two tasks that
	// claim the same resource never run at the same time: the later one waits
	// until the holder finishes. Resource names are opaque (e.g. file paths).
	Claims map[string][]string
	// Retries is how many extra attempts a failed task gets (default 0). Budget
	// stops and cancellation are never retried. Token usage is summed across
	// attempts.
	Retries int
	// TaskTimeout bounds each task's run (0 = no per-task timeout). A timed-out
	// task is marked failed; the parent context is not cancelled, so other tasks
	// keep running.
	TaskTimeout time.Duration
}

// Run executes the tasks. A task starts only if its dependencies succeeded and a
// budget slot is available. A task that cannot start yet because the budget is
// temporarily exhausted is kept pending (not blocked) so a later completion can
// free the budget; it is only marked blocked once nothing is running. Run does
// not return until every started task has finished.
func Run(ctx context.Context, tasks []Task, runFn RunFn, opts Options) (map[string]Result, error) {
	if err := taskgraph.Validate(tasks); err != nil {
		return nil, err
	}
	max := opts.MaxConcurrency
	if max <= 0 {
		max = 2
	}
	budget := opts.Budget
	if budget != nil {
		budget.SetReserve(opts.ReserveTokens)
	}
	deps := make(map[string][]string, len(tasks))
	for _, t := range tasks {
		deps[t.ID] = t.Deps
	}
	// held and the claim helpers are used only by the scheduler goroutine.
	held := make(map[string]string) // resource -> task id holding it
	claims := opts.Claims
	claimsFree := func(id string) bool {
		for _, r := range claims[id] {
			if _, ok := held[r]; ok {
				return false
			}
		}
		return true
	}
	takeClaims := func(id string) {
		for _, r := range claims[id] {
			held[r] = id
		}
	}
	releaseClaims := func(id string) {
		for _, r := range claims[id] {
			if held[r] == id {
				delete(held, r)
			}
		}
	}

	results := make(map[string]Result, len(tasks))
	started := make(map[string]bool, len(tasks))
	notified := make(map[string]bool, len(tasks))
	total := len(tasks)
	inflight := 0
	var wg sync.WaitGroup
	doneCh := make(chan Result, total)

	notify := func(res Result) {
		if opts.OnDone != nil && !notified[res.ID] {
			notified[res.ID] = true
			opts.OnDone(res)
		}
	}

	// classify reports whether a task's dependencies are all settled successfully
	// (ready) or whether at least one dependency did not succeed (blocked).
	classify := func(id string) (ready, blocked bool) {
		for _, d := range deps[id] {
			r, ok := results[d]
			if !ok {
				return false, false
			}
			if r.Status != StatusDone {
				return false, true
			}
		}
		return true, false
	}

	launch := func(id string, h *handle) {
		inflight++
		started[id] = true
		if opts.OnStart != nil {
			opts.OnStart(id)
		}
		var bh BudgetHandle
		if h != nil {
			bh = h
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			start := time.Now()
			// Never start runFn once the context is done. Release the unused
			// pre-reservation with zero usage so no API tokens are counted.
			if ctx.Err() != nil {
				if h != nil && h.held > 0 {
					h.Settle(0, true) // no request was sent: usage is a known zero
				}
				doneCh <- Result{ID: id, Status: StatusCancelled, Duration: time.Since(start)}
				return
			}
			attempts := opts.Retries + 1
			if attempts < 1 {
				attempts = 1
			}
			taskCtx := ctx
			if opts.TaskTimeout > 0 {
				var cancel context.CancelFunc
				taskCtx, cancel = context.WithTimeout(ctx, opts.TaskTimeout)
				defer cancel()
			}
			var (
				output string
				tokens int
				err    error
			)
			for attempt := 0; attempt < attempts; attempt++ {
				if taskCtx.Err() != nil {
					break
				}
				var t int
				output, t, err = runFn(taskCtx, id, bh)
				tokens += t
				if err == nil {
					break
				}
				// Budget stops and cancellation cannot be fixed by retrying.
				if errors.Is(err, ErrBudgetExceeded) || errors.Is(err, ErrBudgetUnknown) || taskCtx.Err() != nil {
					break
				}
			}
			// Release the pre-reserved slot if runFn did not consume it (e.g. it
			// returned early, or was cancelled before its first request).
			if h != nil && h.held > 0 {
				h.Settle(tokens, true)
			}
			res := Result{ID: id, Output: output, Tokens: tokens, Err: err, Duration: time.Since(start)}
			switch {
			case ctx.Err() != nil:
				res.Status = StatusCancelled
			case err != nil:
				res.Status = StatusFailed
				// Budget stops are machine-distinguishable even though the task
				// had started; unknown usage is separated from a definite overrun.
				switch {
				case errors.Is(err, ErrBudgetUnknown):
					res.BlockReason = BlockReasonBudgetUnknown
				case errors.Is(err, ErrBudgetExceeded):
					res.BlockReason = BlockReasonBudget
				}
			default:
				res.Status = StatusDone
			}
			doneCh <- res
		}()
	}

	for len(results) < total {
		if ctx.Err() != nil {
			// Mark tasks that never started as cancelled; started tasks are filled
			// in by the drain below with their real results.
			for _, t := range tasks {
				if _, ok := results[t.ID]; !ok && !started[t.ID] {
					results[t.ID] = Result{ID: t.ID, Status: StatusCancelled}
				}
			}
			break
		}
		progressed := false
		for _, t := range tasks {
			if ctx.Err() != nil {
				break // do not reserve or launch any further task
			}
			if _, done := results[t.ID]; done {
				continue
			}
			if started[t.ID] {
				continue
			}
			ready, blocked := classify(t.ID)
			if blocked {
				results[t.ID] = Result{ID: t.ID, Status: StatusBlocked, BlockReason: BlockReasonDependency, Err: errors.New("dependency did not succeed")}
				progressed = true
				continue
			}
			if ready && inflight < max {
				if !claimsFree(t.ID) {
					continue // a claimed resource is held by a running task
				}
				h := &handle{pool: budget}
				if budget != nil && !h.Reserve() {
					continue // budget temporarily exhausted; retry after a completion
				}
				if budget == nil {
					h = nil
				}
				takeClaims(t.ID)
				launch(t.ID, h)
				progressed = true
			}
		}
		if ctx.Err() != nil {
			// Let the outer loop mark the remaining (never-started) tasks as
			// cancelled rather than blocked.
			continue
		}
		if inflight == 0 {
			// Nothing is running, so any pending task can never start now.
			marked := false
			for {
				changed := false
				for _, t := range tasks {
					if _, done := results[t.ID]; done {
						continue
					}
					if started[t.ID] {
						continue
					}
					ready, blocked := classify(t.ID)
					switch {
					case blocked:
						results[t.ID] = Result{ID: t.ID, Status: StatusBlocked, BlockReason: BlockReasonDependency, Err: errors.New("dependency did not succeed")}
						changed, marked = true, true
					case ready:
						reason, msg := BlockReasonBudget, "token budget exceeded"
						if budget != nil && budget.Unknown() {
							reason, msg = BlockReasonBudgetUnknown, "token budget: usage unknown"
						}
						results[t.ID] = Result{ID: t.ID, Status: StatusBlocked, BlockReason: reason, Err: errors.New(msg)}
						changed, marked = true, true
					}
				}
				if !changed {
					break
				}
			}
			if !marked && !progressed {
				break
			}
			continue
		}
		select {
		case res := <-doneCh:
			if _, ok := results[res.ID]; !ok {
				results[res.ID] = res
			}
			releaseClaims(res.ID)
			inflight--
			notify(res)
		case <-ctx.Done():
		}
	}
	// Wait for every started task to finish, then collect results that were not
	// consumed by the loop (notably on cancellation).
	wg.Wait()
	close(doneCh)
	for res := range doneCh {
		if _, ok := results[res.ID]; !ok {
			results[res.ID] = res
		}
		releaseClaims(res.ID)
		notify(res)
	}
	return results, nil
}

// Summarize returns counts per status.
func Summarize(results map[string]Result) map[Status]int {
	out := map[Status]int{}
	for _, r := range results {
		out[r.Status]++
	}
	return out
}

// Summary is a machine-readable aggregation of a run's results: task counts per
// status, the summed token usage and the task ids in sorted order.
type Summary struct {
	Total       int            `json:"total"`
	Counts      map[Status]int `json:"counts"`
	TotalTokens int            `json:"total_tokens"`
	IDs         []string       `json:"ids"`
}

// Aggregate builds a Summary from results. IDs are sorted so the report is
// deterministic across runs.
func Aggregate(results map[string]Result) Summary {
	s := Summary{Counts: map[Status]int{}, IDs: make([]string, 0, len(results))}
	for id, r := range results {
		s.Total++
		s.Counts[r.Status]++
		s.TotalTokens += r.Tokens
		s.IDs = append(s.IDs, id)
	}
	sort.Strings(s.IDs)
	return s
}

func (r Result) String() string {
	return fmt.Sprintf("%s: %s", r.ID, r.Status)
}
