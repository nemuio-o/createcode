package keepawake

import "testing"

func TestControllerReferenceCounts(t *testing.T) {
	var states []bool
	c := NewControllerWith(func(active bool) { states = append(states, active) })

	releaseA := c.Acquire()
	if c.Active() != 1 {
		t.Fatalf("active after one acquire = %d, want 1", c.Active())
	}
	releaseB := c.Acquire()
	if c.Active() != 2 {
		t.Fatalf("active after two acquires = %d, want 2", c.Active())
	}
	if len(states) != 1 || !states[0] {
		t.Fatalf("OS states after acquires = %v, want [true]", states)
	}

	releaseA()
	releaseA() // idempotent: a second release must not decrement twice
	if c.Active() != 1 {
		t.Fatalf("active after releasing one = %d, want 1", c.Active())
	}
	if len(states) != 1 {
		t.Fatalf("OS states before the last release = %v, want keep-awake still on", states)
	}

	releaseB()
	if c.Active() != 0 {
		t.Fatalf("active after releasing all = %d, want 0", c.Active())
	}
	if len(states) != 2 || states[1] {
		t.Fatalf("OS states = %v, want [true false]", states)
	}
}

func TestControllerNilSink(t *testing.T) {
	c := NewControllerWith(nil)
	release := c.Acquire()
	release()
	if c.Active() != 0 {
		t.Fatalf("active = %d, want 0", c.Active())
	}
}
