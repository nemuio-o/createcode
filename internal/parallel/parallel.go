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

var ErrBudgetExceeded = errors.New("shared token budget exceeded")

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

func (b *Budget) notifyLocked() {
	if b.notify != nil {
		close(b.notify)
	}
	b.notify = make(chan struct{})
}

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

func (b *Budget) Unknown() bool {
	if b == nil {
		return false
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.unknown
}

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

		if err := ctx.Err(); err != nil {
			return err
		}
	}
}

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

func (b *Budget) Used() int {
	if b == nil {
		return 0
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.used
}

type BudgetHandle interface {
	Reserve() bool
	ReserveWait(ctx context.Context) error
	Settle(tokens int, known bool)
}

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

type RunFn func(ctx context.Context, id string, budget BudgetHandle) (string, int, error)

type Options struct {
	MaxConcurrency int
	Budget         *Budget
	ReserveTokens  int
	OnStart        func(id string)
	OnDone         func(Result)

	Claims map[string][]string

	Retries int

	TaskTimeout time.Duration
}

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

	held := make(map[string]string)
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

			if ctx.Err() != nil {
				if h != nil && h.held > 0 {
					h.Settle(0, true)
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

				if errors.Is(err, ErrBudgetExceeded) || errors.Is(err, ErrBudgetUnknown) || taskCtx.Err() != nil {
					break
				}
			}

			if h != nil && h.held > 0 {
				h.Settle(tokens, true)
			}
			res := Result{ID: id, Output: output, Tokens: tokens, Err: err, Duration: time.Since(start)}
			switch {
			case ctx.Err() != nil:
				res.Status = StatusCancelled
			case err != nil:
				res.Status = StatusFailed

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
				break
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
					continue
				}
				h := &handle{pool: budget}
				if budget != nil && !h.Reserve() {
					continue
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

			continue
		}
		if inflight == 0 {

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

func Summarize(results map[string]Result) map[Status]int {
	out := map[Status]int{}
	for _, r := range results {
		out[r.Status]++
	}
	return out
}

type Summary struct {
	Total       int            `json:"total"`
	Counts      map[Status]int `json:"counts"`
	TotalTokens int            `json:"total_tokens"`
	IDs         []string       `json:"ids"`
}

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
