package tenancy

import (
	"maps"
	"sync"
	"time"

	"github.com/google/uuid"
)

type entry struct {
	p         Placement
	fetched   time.Time
	expires   time.Time
	limitsExp time.Time
}

// cache holds positive entries by workspace, a slug index, and the negative entries (negative.go). One mutex; critical sections never do I/O.
type cache struct {
	mu     sync.Mutex
	max    int
	byID   map[uuid.UUID]*entry
	bySlug map[string]uuid.UUID
	negID  map[uuid.UUID]time.Time
	negSlg map[string]time.Time
	gen    uint64 // bumped by invalidate; a fetch that started before a bump must not be cached
}

func newCache(max int) *cache {
	return &cache{max: max, byID: map[uuid.UUID]*entry{}, bySlug: map[string]uuid.UUID{}, negID: map[uuid.UUID]time.Time{}, negSlg: map[string]time.Time{}}
}

func clonePlacement(p Placement) Placement {
	p.Limits.KillSwitches = maps.Clone(p.Limits.KillSwitches)
	return p
}

func (c *cache) lookup(ws uuid.UUID, slug string) (entry, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if ws == uuid.Nil {
		ws = c.bySlug[slug]
	}
	e, ok := c.byID[ws]
	if !ok {
		return entry{}, false
	}
	out := *e
	out.p = clonePlacement(e.p)
	return out, true
}

func (c *cache) generation() uint64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.gen
}

// put stores p unless an invalidate ran since gen was read (the row may predate it).
func (c *cache) put(p Placement, gen uint64, now, expires, limitsExp time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if gen != c.gen {
		return
	}
	if old, ok := c.byID[p.WorkspaceID]; ok && old.p.Slug != p.Slug {
		delete(c.bySlug, old.p.Slug)
	}
	if _, ok := c.byID[p.WorkspaceID]; !ok && len(c.byID) >= c.max {
		c.evictOne()
	}
	c.byID[p.WorkspaceID] = &entry{p: clonePlacement(p), fetched: now, expires: expires, limitsExp: limitsExp}
	c.bySlug[p.Slug] = p.WorkspaceID
	delete(c.negID, p.WorkspaceID)
	delete(c.negSlg, p.Slug)
}

// evictOne frees one slot: the oldest fetched entry. Called with mu held.
func (c *cache) evictOne() {
	var victim uuid.UUID
	var oldest time.Time
	for id, e := range c.byID {
		if oldest.IsZero() || e.fetched.Before(oldest) {
			victim, oldest = id, e.fetched
		}
	}
	c.dropLocked(victim)
}

func (c *cache) dropLocked(ws uuid.UUID) {
	if e, ok := c.byID[ws]; ok {
		if c.bySlug[e.p.Slug] == ws {
			delete(c.bySlug, e.p.Slug)
		}
		delete(c.byID, ws)
	}
}

func (c *cache) setLimits(ws uuid.UUID, l Limits, exp time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if e, ok := c.byID[ws]; ok {
		e.p.Limits = clonePlacement(Placement{Limits: l}).Limits
		e.limitsExp = exp
	}
}

func (c *cache) extendLimits(ws uuid.UUID, exp time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if e, ok := c.byID[ws]; ok {
		e.limitsExp = exp
	}
}

// invalidate drops the cached placement when its epoch is below atLeast (atLeast <= 0 drops unconditionally) and always clears the negative entry.
func (c *cache) invalidate(ws uuid.UUID, atLeast int64) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.gen++
	delete(c.negID, ws)
	if e, ok := c.byID[ws]; ok {
		delete(c.negSlg, e.p.Slug)
		if atLeast <= 0 || e.p.Epoch < atLeast {
			c.dropLocked(ws)
		}
	}
}
