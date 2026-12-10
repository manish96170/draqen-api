package tenancy

import (
	"time"

	"github.com/google/uuid"
)

// DefaultNegativeTTL is how long an unknown tenant is remembered (multi-company-deployment.md 4.2: negative cache 5 s). A flood of requests for
// a wrong slug or id then costs one control-plane read per 5 s, not one per request.
const DefaultNegativeTTL = 5 * time.Second

func (c *cache) isNegative(ws uuid.UUID, slug string, now time.Time) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	var until time.Time
	if ws != uuid.Nil {
		until = c.negID[ws]
	} else {
		until = c.negSlg[slug]
	}
	return now.Before(until)
}

func (c *cache) putNegative(ws uuid.UUID, slug string, gen uint64, until time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if gen != c.gen {
		return
	}
	if len(c.negID)+len(c.negSlg) >= c.max {
		clear(c.negID)
		clear(c.negSlg)
	}
	if ws != uuid.Nil {
		c.negID[ws] = until
		c.dropLocked(ws)
		return
	}
	c.negSlg[slug] = until
	if id, ok := c.bySlug[slug]; ok {
		c.dropLocked(id)
	}
}
