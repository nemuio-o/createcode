package approval

import (
	"context"
	"encoding/json"
	"time"
)

// Approval status values shared with the store.
const (
	StatusPending  = "pending"
	StatusApproved = "approved"
	StatusDenied   = "denied"
	StatusExpired  = "expired"
)

// ApprovalBackend records a pending approval and reports its current status.
type ApprovalBackend interface {
	Request(ctx context.Context, tool, args string) (id string, err error)
	Status(ctx context.Context, id string) (string, error)
}

// ReasonedApprovalBackend is implemented by backends that store why an
// approval was created. The optional interface avoids breaking existing
// backends and test doubles.
type ReasonedApprovalBackend interface {
	RequestWithReason(ctx context.Context, tool, args, reasonCode string) (id string, err error)
}

// AsyncApprover blocks a tool call until another actor decides the approval
// (e.g. POST /api/v1/approvals/{id}/allow) or the timeout elapses. It returns
// false on deny, expiry, timeout, or cancellation.
type AsyncApprover struct {
	Backend ApprovalBackend
	Timeout time.Duration
	Poll    time.Duration
}

func (a *AsyncApprover) Approve(ctx context.Context, tool string, args json.RawMessage) (bool, error) {
	return a.ApproveWithReason(ctx, tool, args, "")
}

func (a *AsyncApprover) ApproveWithReason(ctx context.Context, tool string, args json.RawMessage, reasonCode string) (bool, error) {
	if a == nil || a.Backend == nil {
		return false, nil
	}
	var id string
	var err error
	if backend, ok := a.Backend.(ReasonedApprovalBackend); ok {
		id, err = backend.RequestWithReason(ctx, tool, string(args), reasonCode)
	} else {
		id, err = a.Backend.Request(ctx, tool, string(args))
	}
	if err != nil {
		return false, err
	}
	poll := a.Poll
	if poll <= 0 {
		poll = 500 * time.Millisecond
	}
	var deadline <-chan time.Time
	if a.Timeout > 0 {
		t := time.NewTimer(a.Timeout)
		defer t.Stop()
		deadline = t.C
	}
	for {
		st, err := a.Backend.Status(ctx, id)
		if err != nil {
			return false, err
		}
		switch st {
		case StatusApproved:
			return true, nil
		case StatusDenied, StatusExpired:
			return false, nil
		}
		select {
		case <-ctx.Done():
			return false, ctx.Err()
		case <-deadline:
			return false, nil
		case <-time.After(poll):
		}
	}
}
