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

// Items adds n objects; non-positive n is ignored.
func (c *Cost) Items(n int) {
	if n <= 0 {
		return
	}
	c.mu.Lock()
	c.items += n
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
