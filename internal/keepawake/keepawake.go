package keepawake

import "sync"

type Controller struct {
	mu    sync.Mutex
	count int
	set   func(active bool)
}

func NewController() *Controller { return &Controller{set: osSetAwake} }

func NewControllerWith(set func(active bool)) *Controller {
	if set == nil {
		set = func(bool) {}
	}
	return &Controller{set: set}
}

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

func (c *Controller) Active() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.count
}
