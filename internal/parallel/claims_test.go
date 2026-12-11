package parallel

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// claimRunFn runs a task then sleeps, tracking peak concurrency.
func claimRunFn(mu *sync.Mutex, concurrent, maxSeen *int32) RunFn {
	return func(ctx context.Context, id string, h BudgetHandle) (string, int, error) {
		n := atomic.AddInt32(concurrent, 1)
		mu.Lock()
		if n > *maxSeen {
			*maxSeen = n
		}
		mu.Unlock()
		time.Sleep(30 * time.Millisecond)
		atomic.AddInt32(concurrent, -1)
		return id, 0, nil
	}
}

func TestClaimsSerializeSameResource(t *testing.T) {
	tasks := []Task{{ID: "a"}, {ID: "b"}}
	var concurrent, maxSeen int32
	var mu sync.Mutex
	results, err := Run(context.Background(), tasks, claimRunFn(&mu, &concurrent, &maxSeen), Options{
		MaxConcurrency: 2,
		Claims:         map[string][]string{"a": {"file.go"}, "b": {"file.go"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if maxSeen != 1 {
		t.Fatalf("max concurrency = %d, want 1 (shared resource must serialize)", maxSeen)
	}
	for _, id := range []string{"a", "b"} {
		if results[id].Status != StatusDone {
			t.Fatalf("task %s = %+v", id, results[id])
		}
	}
}

func TestClaimsDistinctResourcesRunParallel(t *testing.T) {
	tasks := []Task{{ID: "a"}, {ID: "b"}}
	var concurrent, maxSeen int32
	var mu sync.Mutex
	results, err := Run(context.Background(), tasks, claimRunFn(&mu, &concurrent, &maxSeen), Options{
		MaxConcurrency: 2,
		Claims:         map[string][]string{"a": {"x"}, "b": {"y"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if maxSeen != 2 {
		t.Fatalf("max concurrency = %d, want 2 (distinct resources)", maxSeen)
	}
	if results["a"].Status != StatusDone || results["b"].Status != StatusDone {
		t.Fatalf("results = %+v", results)
	}
}

func TestClaimsAllSerializeAndComplete(t *testing.T) {
	tasks := []Task{{ID: "a"}, {ID: "b"}, {ID: "c"}}
	var concurrent, maxSeen int32
	var mu sync.Mutex
	results, err := Run(context.Background(), tasks, claimRunFn(&mu, &concurrent, &maxSeen), Options{
		MaxConcurrency: 3,
		Claims: map[string][]string{
			"a": {"shared"}, "b": {"shared"}, "c": {"shared"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if maxSeen != 1 {
		t.Fatalf("max concurrency = %d, want 1", maxSeen)
	}
	for _, id := range []string{"a", "b", "c"} {
		if results[id].Status != StatusDone {
			t.Fatalf("task %s = %+v", id, results[id])
		}
	}
}
