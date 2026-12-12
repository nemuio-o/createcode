package parallel

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestTaskTimeoutFailsHungTask(t *testing.T) {
	tasks := []Task{{ID: "a"}}
	runFn := func(ctx context.Context, id string, h BudgetHandle) (string, int, error) {
		<-ctx.Done()
		return "", 0, ctx.Err()
	}
	start := time.Now()
	results, err := Run(context.Background(), tasks, runFn, Options{TaskTimeout: 40 * time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	if results["a"].Status != StatusFailed {
		t.Fatalf("result = %+v, want failed", results["a"])
	}
	if !errors.Is(results["a"].Err, context.DeadlineExceeded) {
		t.Fatalf("err = %v, want DeadlineExceeded", results["a"].Err)
	}
	if time.Since(start) > 2*time.Second {
		t.Fatalf("timeout not honored: took %v", time.Since(start))
	}
}

func TestTaskTimeoutIsolatesOthers(t *testing.T) {
	tasks := []Task{{ID: "slow"}, {ID: "fast"}}
	runFn := func(ctx context.Context, id string, h BudgetHandle) (string, int, error) {
		if id == "slow" {
			<-ctx.Done()
			return "", 0, ctx.Err()
		}
		return "ok", 0, nil
	}
	results, err := Run(context.Background(), tasks, runFn, Options{MaxConcurrency: 2, TaskTimeout: 50 * time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	if results["fast"].Status != StatusDone {
		t.Fatalf("fast = %+v, want done", results["fast"])
	}
	if results["slow"].Status != StatusFailed {
		t.Fatalf("slow = %+v, want failed", results["slow"])
	}
}

func TestNoTaskTimeoutByDefault(t *testing.T) {
	tasks := []Task{{ID: "a"}}
	runFn := func(ctx context.Context, id string, h BudgetHandle) (string, int, error) {
		return "ok", 0, nil
	}
	results, err := Run(context.Background(), tasks, runFn, Options{})
	if err != nil || results["a"].Status != StatusDone {
		t.Fatalf("results = %+v, err = %v", results, err)
	}
}
