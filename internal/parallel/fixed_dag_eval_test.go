package parallel

import (
	"context"
	"errors"
	"sort"
	"sync"
	"testing"
	"time"
)

var fixedDAG = []Task{
	{ID: "A"},
	{ID: "B", Deps: []string{"A"}},
	{ID: "C", Deps: []string{"A"}},
	{ID: "D", Deps: []string{"B"}},
	{ID: "E", Deps: []string{"B", "C"}},
	{ID: "F", Deps: []string{"C"}},
	{ID: "G", Deps: []string{"D", "E", "F"}},
}

type fixedDAGRun struct {
	Elapsed  time.Duration
	Results  map[string]Result
	Used     int
	Unknown  bool
	Effects  map[string]int
	Attempts map[string]int
}

func runFixedDAG(t *testing.T, maxConcurrency int, failOnce string) fixedDAGRun {
	t.Helper()
	effects := make(map[string]int, len(fixedDAG))
	attempts := make(map[string]int, len(fixedDAG))
	var mu sync.Mutex
	budget := NewBudget(70)
	start := time.Now()
	results, err := Run(context.Background(), fixedDAG, func(ctx context.Context, id string, _ BudgetHandle) (string, int, error) {
		mu.Lock()
		attempts[id]++
		attempt := attempts[id]
		mu.Unlock()
		if id == failOnce && attempt == 1 {
			return "", 0, errors.New("injected once")
		}
		time.Sleep(12 * time.Millisecond)
		mu.Lock()
		effects[id]++
		mu.Unlock()
		return id, 10, nil
	}, Options{
		MaxConcurrency: maxConcurrency,
		Budget:         budget,
		ReserveTokens:  10,
		Retries:        1,
	})
	if err != nil {
		t.Fatal(err)
	}
	return fixedDAGRun{
		Elapsed:  time.Since(start),
		Results:  results,
		Used:     budget.Used(),
		Unknown:  budget.Unknown(),
		Effects:  effects,
		Attempts: attempts,
	}
}

func medianDuration(values []time.Duration) time.Duration {
	sort.Slice(values, func(i, j int) bool { return values[i] < values[j] })
	return values[len(values)/2]
}

func assertFixedDAGOracle(t *testing.T, run fixedDAGRun) {
	t.Helper()
	if len(run.Results) != len(fixedDAG) || run.Used != 70 || run.Unknown {
		t.Fatalf("run oracle failed: results=%d used=%d unknown=%t", len(run.Results), run.Used, run.Unknown)
	}
	for _, task := range fixedDAG {
		result := run.Results[task.ID]
		if result.Status != StatusDone {
			t.Fatalf("task %s = %s (%v)", task.ID, result.Status, result.Err)
		}
		if run.Effects[task.ID] != 1 {
			t.Fatalf("task %s physical effects = %d", task.ID, run.Effects[task.ID])
		}
	}
}

func TestFixedSevenNodeDAGBenchmark(t *testing.T) {
	sequential := make([]time.Duration, 0, 10)
	parallelRuns := make([]time.Duration, 0, 10)
	for i := 0; i < 10; i++ {
		seq := runFixedDAG(t, 1, "")
		par := runFixedDAG(t, 2, "")
		assertFixedDAGOracle(t, seq)
		assertFixedDAGOracle(t, par)
		sequential = append(sequential, seq.Elapsed)
		parallelRuns = append(parallelRuns, par.Elapsed)
	}
	seqMedian := medianDuration(sequential)
	parMedian := medianDuration(parallelRuns)
	t.Logf("fixed_dag runs=10 nodes=7 seq_median=%s parallel_median=%s speedup=%.2fx tokens=70 effects=7", seqMedian, parMedian, float64(seqMedian)/float64(parMedian))
}

func TestFixedSevenNodeDAGRetryKeepsEffectCountObservable(t *testing.T) {
	run := runFixedDAG(t, 2, "E")
	assertFixedDAGOracle(t, run)
	if run.Attempts["E"] != 2 {
		t.Fatalf("E attempts = %d, want 2", run.Attempts["E"])
	}
	for id, attempts := range run.Attempts {
		if id != "E" && attempts != 1 {
			t.Fatalf("%s attempts = %d, want 1", id, attempts)
		}
	}
	t.Logf("fixed_dag retry node=E attempts=2 physical_effects=%d tokens=%d", run.Effects["E"], run.Used)
}
