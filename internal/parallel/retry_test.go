package parallel

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
)

func TestRetrySucceedsAfterFailure(t *testing.T) {
	tasks := []Task{{ID: "a"}}
	var calls int32
	runFn := func(context.Context, string, BudgetHandle) (string, int, error) {
		if atomic.AddInt32(&calls, 1) == 1 {
			return "", 3, errors.New("transient")
		}
		return "ok", 2, nil
	}
	results, err := Run(context.Background(), tasks, runFn, Options{Retries: 1})
	if err != nil {
		t.Fatal(err)
	}
	if results["a"].Status != StatusDone || results["a"].Output != "ok" {
		t.Fatalf("result = %+v", results["a"])
	}
	if calls != 2 {
		t.Fatalf("calls = %d, want 2", calls)
	}
	if results["a"].Tokens != 5 {
		t.Fatalf("tokens = %d, want 5 (summed)", results["a"].Tokens)
	}
}

func TestRetryExhaustedFails(t *testing.T) {
	tasks := []Task{{ID: "a"}}
	var calls int32
	runFn := func(context.Context, string, BudgetHandle) (string, int, error) {
		atomic.AddInt32(&calls, 1)
		return "", 0, errors.New("always")
	}
	results, err := Run(context.Background(), tasks, runFn, Options{Retries: 1})
	if err != nil {
		t.Fatal(err)
	}
	if results["a"].Status != StatusFailed {
		t.Fatalf("result = %+v", results["a"])
	}
	if calls != 2 {
		t.Fatalf("calls = %d, want 2 (1 + 1 retry)", calls)
	}
}

func TestNoRetryByDefault(t *testing.T) {
	tasks := []Task{{ID: "a"}}
	var calls int32
	runFn := func(context.Context, string, BudgetHandle) (string, int, error) {
		atomic.AddInt32(&calls, 1)
		return "", 0, errors.New("x")
	}
	if _, err := Run(context.Background(), tasks, runFn, Options{}); err != nil {
		t.Fatal(err)
	}
	if calls != 1 {
		t.Fatalf("calls = %d, want 1", calls)
	}
}

func TestRetrySkipsBudgetStops(t *testing.T) {
	tasks := []Task{{ID: "a"}}
	var calls int32
	runFn := func(context.Context, string, BudgetHandle) (string, int, error) {
		atomic.AddInt32(&calls, 1)
		return "", 0, ErrBudgetExceeded
	}
	results, err := Run(context.Background(), tasks, runFn, Options{Retries: 3})
	if err != nil {
		t.Fatal(err)
	}
	if calls != 1 {
		t.Fatalf("calls = %d, want 1 (budget stop not retried)", calls)
	}
	if results["a"].BlockReason != BlockReasonBudget {
		t.Fatalf("block reason = %q, want budget", results["a"].BlockReason)
	}
}
