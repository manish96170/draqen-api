package reqctx

// Add adds request cost units (handlers add the real cost); negative values are ignored.
func (c *Cost) Add(units float64) {
	if units <= 0 {
		return
	}
	c.mu.Lock()
	c.units += units
	c.mu.Unlock()
}

// Items adds n objects: the count grows by n and the cost by n units (12-api-conventions section 8: one unit per object), in one step.
// Add is for the extra scalar and include cost on top; never call Add for objects already passed to Items. Non-positive n is ignored.
func (c *Cost) Items(n int) {
	if n <= 0 {
		return
	}
	c.mu.Lock()
	c.items += n
	c.units += float64(n)
	c.mu.Unlock()
}

// Total returns the accumulated units (the actual cost passed to ratelimit.Limiter.Settle).
func (c *Cost) Total() float64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.units
}

// Count returns the accumulated object count.
func (c *Cost) Count() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.items
}
