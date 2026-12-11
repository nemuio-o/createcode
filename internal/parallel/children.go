package parallel

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"sync"
	"time"
)

// StatusRunning is the state of a tracked child that has not finished yet.
const StatusRunning Status = "running"

// NoExitCode marks a child that never started a process, so it has no exit code.
const NoExitCode = -1

// ErrUnknownChild is returned when a caller waits on an unregistered child id.
var ErrUnknownChild = errors.New("unknown child")

// ChildState is an immutable snapshot of one tracked child run.
type ChildState struct {
	ID       string `json:"id"`
	Status   Status `json:"status"`
	ExitCode *int   `json:"exit_code"`
	Summary  string `json:"summary"`
}

// Children tracks child runs in memory so a parent can park on their completion
// without polling.
type Children struct {
	mu      sync.Mutex
	entries map[string]ChildState
	notify  chan struct{}
}

func NewChildren() *Children {
	return &Children{entries: map[string]ChildState{}, notify: make(chan struct{})}
}

// Start registers a child as running, reporting false when the id is taken.
func (c *Children) Start(id string) bool {
	if id == "" {
		return false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, ok := c.entries[id]; ok {
		return false
	}
	c.entries[id] = ChildState{ID: id, Status: StatusRunning}
	c.signalLocked()
	return true
}

// Finish records a terminal state for a child, reporting false when the id is
// unknown or already finished. exitCode is NoExitCode when no process ran.
func (c *Children) Finish(id string, status Status, exitCode int, summary string) bool {
	switch status {
	case StatusDone, StatusFailed, StatusBlocked, StatusCancelled:
	default:
		return false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	cur, ok := c.entries[id]
	if !ok || cur.Status != StatusRunning {
		return false
	}
	var code *int
	if exitCode != NoExitCode {
		code = &exitCode
	}
	c.entries[id] = ChildState{ID: id, Status: status, ExitCode: code, Summary: summary}
	c.signalLocked()
	return true
}

// signalLocked wakes parked waiters. The caller must hold c.mu.
func (c *Children) signalLocked() {
	close(c.notify)
	c.notify = make(chan struct{})
}

// Wait parks until every requested child is terminal or the timeout elapses.
// An empty ids waits for the children known at the call. A timeout returns the
// current states (unfinished children stay running) without an error; a
// cancelled context unblocks the park and returns ctx.Err().
func (c *Children) Wait(ctx context.Context, ids []string, timeout time.Duration) ([]ChildState, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	targets, err := c.targets(ids)
	if err != nil {
		return nil, err
	}
	if len(targets) == 0 {
		return []ChildState{}, nil
	}
	var expired <-chan time.Time
	if timeout > 0 {
		timer := time.NewTimer(timeout)
		defer timer.Stop()
		expired = timer.C
	}
	for {
		c.mu.Lock()
		states, done := c.snapshotLocked(targets)
		changed := c.notify
		c.mu.Unlock()
		if done {
			return states, nil
		}
		select {
		case <-changed:
		case <-expired:
			return c.snapshot(targets), nil
		case <-ctx.Done():
			return c.snapshot(targets), ctx.Err()
		}
	}
}

func (c *Children) targets(ids []string) ([]string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(ids) == 0 {
		out := make([]string, 0, len(c.entries))
		for id := range c.entries {
			out = append(out, id)
		}
		sort.Strings(out)
		return out, nil
	}
	seen := make(map[string]bool, len(ids))
	out := make([]string, 0, len(ids))
	for _, id := range ids {
		if seen[id] {
			continue
		}
		seen[id] = true
		if _, ok := c.entries[id]; !ok {
			return nil, fmt.Errorf("%w: %s", ErrUnknownChild, id)
		}
		out = append(out, id)
	}
	return out, nil
}

func (c *Children) snapshot(ids []string) []ChildState {
	c.mu.Lock()
	defer c.mu.Unlock()
	states, _ := c.snapshotLocked(ids)
	return states
}

func (c *Children) snapshotLocked(ids []string) ([]ChildState, bool) {
	states := make([]ChildState, 0, len(ids))
	done := true
	for _, id := range ids {
		state, ok := c.entries[id]
		if !ok {
			continue
		}
		states = append(states, state)
		if state.Status == StatusRunning {
			done = false
		}
	}
	return states, done
}
