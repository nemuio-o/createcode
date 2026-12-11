package tool

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/nemuio-o/createcode/internal/parallel"
)

const (
	defaultWaitChildrenTimeout = 600 * time.Second
	maxWaitChildrenTimeout     = 3600 * time.Second
)

var ErrWaitChildrenUnavailable = errors.New("wait_children is unavailable: no child registry")

type childrenKey struct{}

// WithChildren attaches the registry wait_children reads. Spawners share the
// same registry with the parent agent so children appear as they start.
func WithChildren(ctx context.Context, children *parallel.Children) context.Context {
	return context.WithValue(ctx, childrenKey{}, children)
}

func ChildrenFromContext(ctx context.Context) (*parallel.Children, bool) {
	children, ok := ctx.Value(childrenKey{}).(*parallel.Children)
	return children, ok && children != nil
}

// WaitChildrenTool parks until child runs finish, using the registry's change
// channel instead of polling. The wait runs inside one agent turn, so it does
// not spend the auto-continue turn budget.
type WaitChildrenTool struct {
	Children *parallel.Children // overrides the context registry when set
}

func (WaitChildrenTool) Name() string { return "wait_children" }
func (WaitChildrenTool) Description() string {
	return "Wait for child agent runs to finish without polling. Omit ids to wait for all children (returns immediately when there are none). Returns {children: [{id, status, exit_code, summary}]}; on timeout unfinished children stay status=running and it is not an error."
}
func (WaitChildrenTool) RequiresApproval() bool { return false }
func (WaitChildrenTool) Parameters() json.RawMessage {
	return json.RawMessage(`{"type":"object","properties":{"ids":{"type":"array","items":{"type":"string"}},"timeout_sec":{"type":"integer","minimum":0,"maximum":3600}}}`)
}

func (t WaitChildrenTool) Run(ctx context.Context, raw json.RawMessage) (Result, error) {
	var a struct {
		IDs        []string `json:"ids"`
		TimeoutSec int      `json:"timeout_sec"`
	}
	if err := json.Unmarshal(raw, &a); err != nil {
		return Result{}, err
	}
	timeout := defaultWaitChildrenTimeout
	if a.TimeoutSec != 0 {
		if a.TimeoutSec < 0 || a.TimeoutSec > int(maxWaitChildrenTimeout/time.Second) {
			return Result{}, fmt.Errorf("timeout_sec must be between 0 and %d", int(maxWaitChildrenTimeout/time.Second))
		}
		timeout = time.Duration(a.TimeoutSec) * time.Second
	}
	children := t.Children
	if children == nil {
		children, _ = ChildrenFromContext(ctx)
	}
	if children == nil {
		return Result{}, ErrWaitChildrenUnavailable
	}
	states, err := children.Wait(ctx, a.IDs, timeout)
	if err != nil {
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			return Result{}, fmt.Errorf("wait_children aborted: %w", err)
		}
		return Result{}, err
	}
	payload, err := json.Marshal(map[string]any{"children": states})
	if err != nil {
		return Result{}, err
	}
	return Result{
		Title:    "wait_children",
		Output:   string(payload),
		Metadata: map[string]any{"children": states},
	}, nil
}
