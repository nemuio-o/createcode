package parallel

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestChildrenWaitAll(t *testing.T) {
	c := NewChildren()
	if !c.Start("a") || !c.Start("b") {
		t.Fatal("Start failed")
	}
	if c.Start("a") {
		t.Fatal("duplicate Start should fail")
	}
	if !c.Finish("a", StatusDone, 0, "ok") {
		t.Fatal("Finish a failed")
	}
	go func() {
		time.Sleep(20 * time.Millisecond)
		c.Finish("b", StatusCancelled, NoExitCode, "")
	}()
	start := time.Now()
	states, err := c.Wait(context.Background(), nil, 5*time.Second)
	if err != nil {
		t.Fatalf("Wait: %v", err)
	}
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Fatalf("Wait took %s; completion should wake it", elapsed)
	}
	if len(states) != 2 || states[0].ID != "a" || states[1].ID != "b" {
		t.Fatalf("states = %+v", states)
	}
	if states[0].Status != StatusDone || states[0].ExitCode == nil || *states[0].ExitCode != 0 {
		t.Fatalf("a = %+v", states[0])
	}
	if states[1].Status != StatusCancelled || states[1].ExitCode != nil {
		t.Fatalf("b = %+v", states[1])
	}
}

func TestChildrenWaitPreservesRequestedOrder(t *testing.T) {
	c := NewChildren()
	c.Start("a")
	c.Start("b")
	c.Finish("a", StatusDone, 0, "")
	c.Finish("b", StatusDone, 0, "")
	states, err := c.Wait(context.Background(), []string{"b", "a", "b"}, time.Second)
	if err != nil {
		t.Fatalf("Wait: %v", err)
	}
	if len(states) != 2 || states[0].ID != "b" || states[1].ID != "a" {
		t.Fatalf("states = %+v", states)
	}
}

func TestChildrenWaitTimeoutKeepsRunning(t *testing.T) {
	c := NewChildren()
	c.Start("slow")
	start := time.Now()
	states, err := c.Wait(context.Background(), nil, 50*time.Millisecond)
	if err != nil {
		t.Fatalf("timeout should not be an error: %v", err)
	}
	if elapsed := time.Since(start); elapsed < 40*time.Millisecond || elapsed > time.Second {
		t.Fatalf("timeout elapsed = %s", elapsed)
	}
	if len(states) != 1 || states[0].Status != StatusRunning || states[0].ExitCode != nil {
		t.Fatalf("states = %+v", states)
	}
}

func TestChildrenWaitCancelled(t *testing.T) {
	c := NewChildren()
	c.Start("a")
	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		time.Sleep(20 * time.Millisecond)
		cancel()
	}()
	start := time.Now()
	_, err := c.Wait(ctx, nil, 5*time.Second)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v", err)
	}
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Fatalf("cancel took %s; cancellation should wake the park", elapsed)
	}
}

func TestChildrenWaitUnknownChild(t *testing.T) {
	c := NewChildren()
	if _, err := c.Wait(context.Background(), []string{"ghost"}, time.Second); !errors.Is(err, ErrUnknownChild) {
		t.Fatalf("err = %v", err)
	}
}

func TestChildrenFinishRejectsInvalidState(t *testing.T) {
	c := NewChildren()
	c.Start("a")
	if c.Finish("a", StatusRunning, 0, "") {
		t.Fatal("Finish must reject the running status")
	}
	if c.Finish("ghost", StatusDone, 0, "") {
		t.Fatal("Finish must reject an unknown child")
	}
	if !c.Finish("a", StatusDone, 0, "") {
		t.Fatal("Finish failed")
	}
	if c.Finish("a", StatusDone, 0, "") {
		t.Fatal("Finish must reject a second terminal state")
	}
}
