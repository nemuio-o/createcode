package run

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestLimiterGlobalLimit(t *testing.T) {
	ctx := context.Background()
	l := NewLimiter(2, 0)
	r1, err := l.Acquire(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	r2, err := l.Acquire(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	if g, _ := l.Active(""); g != 2 {
		t.Fatalf("active = %d, want 2", g)
	}
	if _, ok := l.TryAcquire(""); ok {
		t.Fatal("TryAcquire succeeded at the global limit")
	}
	r1()
	r3, ok := l.TryAcquire("")
	if !ok {
		t.Fatal("TryAcquire failed after release")
	}
	r2()
	r3()
	if g, _ := l.Active(""); g != 0 {
		t.Fatalf("active = %d, want 0", g)
	}
}

func TestLimiterPerSessionLimit(t *testing.T) {
	ctx := context.Background()
	l := NewLimiter(0, 1)
	ra, err := l.Acquire(ctx, "a")
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := l.TryAcquire("a"); ok {
		t.Fatal("second slot for session a")
	}
	rb, ok := l.TryAcquire("b")
	if !ok {
		t.Fatal("session b should be allowed while a is saturated")
	}
	ra()
	rc, ok := l.TryAcquire("a")
	if !ok {
		t.Fatal("session a should free after release")
	}
	rb()
	rc()
}

func TestLimiterEmptySessionCountsGlobal(t *testing.T) {
	ctx := context.Background()
	l := NewLimiter(1, 1)
	r, err := l.Acquire(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := l.TryAcquire("a"); ok {
		t.Fatal("global limit should apply to a new session")
	}
	r()
	ra, ok := l.TryAcquire("a")
	if !ok {
		t.Fatal("session a should be allowed after the global slot frees")
	}
	if g, s := l.Active("a"); g != 1 || s != 1 {
		t.Fatalf("active = %d/%d, want 1/1", g, s)
	}
	ra()
}

func TestLimiterAcquireBlocksUntilRelease(t *testing.T) {
	l := NewLimiter(1, 0)
	rel, err := l.Acquire(context.Background(), "")
	if err != nil {
		t.Fatal(err)
	}
	acquired := make(chan struct{})
	go func() {
		r, err := l.Acquire(context.Background(), "")
		if err == nil {
			r()
		}
		close(acquired)
	}()
	select {
	case <-acquired:
		t.Fatal("second acquire did not block")
	case <-time.After(50 * time.Millisecond):
	}
	rel()
	select {
	case <-acquired:
	case <-time.After(2 * time.Second):
		t.Fatal("acquire did not unblock after release")
	}
}

func TestLimiterAcquireContextCancelled(t *testing.T) {
	l := NewLimiter(1, 0)
	rel, err := l.Acquire(context.Background(), "")
	if err != nil {
		t.Fatal(err)
	}
	defer rel()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()
	if _, err := l.Acquire(ctx, ""); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err = %v, want DeadlineExceeded", err)
	}
	if g, _ := l.Active(""); g != 1 {
		t.Fatalf("active = %d, want 1 (no reservation on failure)", g)
	}
}

func TestLimiterReleaseIdempotent(t *testing.T) {
	ctx := context.Background()
	l := NewLimiter(1, 1)
	r, err := l.Acquire(ctx, "s")
	if err != nil {
		t.Fatal(err)
	}
	r()
	r()
	r()
	if g, s := l.Active("s"); g != 0 || s != 0 {
		t.Fatalf("active = %d/%d, want 0/0 after double release", g, s)
	}
	if _, ok := l.TryAcquire("s"); !ok {
		t.Fatal("slot not reusable after idempotent release")
	}
}

func TestLimiterNilUnlimited(t *testing.T) {
	var l *Limiter
	rel, err := l.Acquire(context.Background(), "x")
	if err != nil {
		t.Fatalf("nil limiter Acquire err = %v", err)
	}
	if rel == nil {
		t.Fatal("nil limiter Acquire returned nil release")
	}
	rel()
	if _, ok := l.TryAcquire("x"); !ok {
		t.Fatal("nil limiter TryAcquire should succeed")
	}
	if g, s := l.Active("x"); g != 0 || s != 0 {
		t.Fatalf("nil limiter active = %d/%d, want 0/0", g, s)
	}
}

func TestLimiterUnlimitedAndClamp(t *testing.T) {
	l := NewLimiter(-1, -1)
	var rels []func()
	for i := 0; i < 100; i++ {
		r, ok := l.TryAcquire("s")
		if !ok {
			t.Fatalf("unlimited limiter refused at %d", i)
		}
		rels = append(rels, r)
	}
	if g, s := l.Active("s"); g != 100 || s != 100 {
		t.Fatalf("active = %d/%d, want 100/100", g, s)
	}
	for _, r := range rels {
		r()
	}
	if g, _ := l.Active(""); g != 0 {
		t.Fatalf("active = %d, want 0", g)
	}
}
