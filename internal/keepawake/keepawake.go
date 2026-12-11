// Package keepawake keeps the machine from sleeping while at least one run is
// active. The OS call is made on a dedicated, locked thread because
// SetThreadExecutionState applies per thread; the counter is process-wide so
// overlapping runs hold the state until the last one ends.
package keepawake

import "sync"

// Controller reference-counts active runs and applies the OS state on the
// transitions zero-to-one and one-to-zero.
type Controller struct {
	mu    sync.Mutex
	count int
	set   func(active bool)
}

// NewController returns a controller that drives the real OS call.
func NewController() *Controller { return &Controller{set: osSetAwake} }

// NewControllerWith returns a controller that reports state changes through set
// instead of the OS. It is used by tests.
func NewControllerWith(set func(active bool)) *Controller {
	if set == nil {
		set = func(bool) {}
	}
	return &Controller{set: set}
}

// Acquire marks one run active and returns a release function. The first
// acquire enables keep-awake; the release that brings the count to zero disables
// it. Release is safe to call more than once.
func (c *Controller) Acquire() (release func()) {
	c.mu.Lock()
	c.count++
	if c.count == 1 {
		c.set(true)
	}
	c.mu.Unlock()

	var once sync.Once
	return func() {
		once.Do(func() {
			c.mu.Lock()
			defer c.mu.Unlock()
			if c.count > 0 {
				c.count--
			}
			if c.count == 0 {
				c.set(false)
			}
		})
	}
}

// Active reports how many runs currently hold keep-awake.
func (c *Controller) Active() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.count
}
