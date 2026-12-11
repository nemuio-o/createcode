package approval

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"
)

type fakeBackend struct {
	statuses []string // returned in order, last repeated
	calls    int
	reqTool  string
	reqArgs  string
	reason   string
}

func (f *fakeBackend) Request(_ context.Context, tool, args string) (string, error) {
	f.reqTool, f.reqArgs = tool, args
	return "ap_1", nil
}

func (f *fakeBackend) RequestWithReason(ctx context.Context, tool, args, reason string) (string, error) {
	f.reason = reason
	return f.Request(ctx, tool, args)
}

func (f *fakeBackend) Status(context.Context, string) (string, error) {
	f.calls++
	if len(f.statuses) == 0 {
		return StatusPending, nil
	}
	if f.calls-1 >= len(f.statuses) {
		return f.statuses[len(f.statuses)-1], nil
	}
	return f.statuses[f.calls-1], nil
}

func TestAsyncApproverApproved(t *testing.T) {
	fb := &fakeBackend{statuses: []string{StatusPending, StatusApproved}}
	a := &AsyncApprover{Backend: fb, Poll: time.Millisecond, Timeout: time.Second}
	ok, err := a.Approve(context.Background(), "bash", json.RawMessage(`{"command":"rm"}`))
	if err != nil || !ok {
		t.Fatalf("ok=%v err=%v", ok, err)
	}
	if fb.reqTool != "bash" || fb.reqArgs != `{"command":"rm"}` {
		t.Fatalf("request = %q/%q", fb.reqTool, fb.reqArgs)
	}
}

func TestAsyncApproverDenied(t *testing.T) {
	fb := &fakeBackend{statuses: []string{StatusDenied}}
	a := &AsyncApprover{Backend: fb, Poll: time.Millisecond, Timeout: time.Second}
	if ok, err := a.Approve(context.Background(), "bash", nil); err != nil || ok {
		t.Fatalf("ok=%v err=%v, want denied", ok, err)
	}
}

func TestAsyncApproverPersistsReasonWhenBackendSupportsIt(t *testing.T) {
	fb := &fakeBackend{statuses: []string{StatusApproved}}
	a := &AsyncApprover{Backend: fb, Poll: time.Millisecond, Timeout: time.Second}
	ok, err := a.ApproveWithReason(context.Background(), "bash", json.RawMessage(`{"command":"go test"}`), ReasonRepeatedToolCall)
	if err != nil || !ok {
		t.Fatalf("ok=%v err=%v", ok, err)
	}
	if fb.reason != ReasonRepeatedToolCall {
		t.Fatalf("persisted reason = %q, want %q", fb.reason, ReasonRepeatedToolCall)
	}
}

func TestAsyncApproverTimeout(t *testing.T) {
	fb := &fakeBackend{statuses: []string{StatusPending}}
	a := &AsyncApprover{Backend: fb, Poll: time.Millisecond, Timeout: 20 * time.Millisecond}
	if ok, err := a.Approve(context.Background(), "bash", nil); err != nil || ok {
		t.Fatalf("ok=%v err=%v, want timeout=false", ok, err)
	}
}

func TestAsyncApproverCancel(t *testing.T) {
	fb := &fakeBackend{statuses: []string{StatusPending}}
	a := &AsyncApprover{Backend: fb, Poll: time.Millisecond}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := a.Approve(ctx, "bash", nil); !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
}
