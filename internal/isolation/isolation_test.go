package isolation

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestIsolateLockSerializesAndHonorsCancellation(t *testing.T) {
	firstRelease, err := acquireIsolateLock(context.Background(), "lock-test")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Millisecond)
	defer cancel()
	if _, err := acquireIsolateLock(ctx, "lock-test"); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("waiting acquire error = %v, want context deadline", err)
	}
	firstRelease()

	thirdRelease, err := acquireIsolateLock(context.Background(), "lock-test")
	if err != nil {
		t.Fatalf("acquire after release: %v", err)
	}
	thirdRelease()

	isolateLockRegistry.Lock()
	defer isolateLockRegistry.Unlock()
	if _, ok := isolateLockRegistry.items["lock-test"]; ok {
		t.Fatal("released lock remained in registry")
	}
}

func TestIsolateLockSerializesConcurrentCallers(t *testing.T) {
	const callers = 12
	start := make(chan struct{})
	var active, maximum atomic.Int32
	var group sync.WaitGroup
	for range callers {
		group.Add(1)
		go func() {
			defer group.Done()
			<-start
			release, err := acquireIsolateLock(context.Background(), "concurrent-lock-test")
			if err != nil {
				t.Errorf("acquire lock: %v", err)
				return
			}
			current := active.Add(1)
			for observed := maximum.Load(); current > observed && !maximum.CompareAndSwap(observed, current); observed = maximum.Load() {
			}
			time.Sleep(time.Millisecond)
			active.Add(-1)
			release()
		}()
	}
	close(start)
	group.Wait()
	if got := maximum.Load(); got != 1 {
		t.Fatalf("maximum simultaneous holders=%d, want 1", got)
	}
}
