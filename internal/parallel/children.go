package parallel

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"sync"
	"time"
)

const StatusRunning Status = "running"

const NoExitCode = -1

var ErrUnknownChild = errors.New("unknown child")

type ChildState struct {
	ID       string `json:"id"`
	Status   Status `json:"status"`
	ExitCode *int   `json:"exit_code"`
	Summary  string `json:"summary"`
}

type Children struct {
	mu      sync.Mutex
	entries map[string]ChildState
	notify  chan struct{}
}

func NewChildren() *Children {
	return &Children{entries: map[string]ChildState{}, notify: make(chan struct{})}
}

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

func (c *Children) signalLocked() {
	close(c.notify)
	c.notify = make(chan struct{})
}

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
