package store

import (
	"slices"
	"sync"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/tenantcache"
)

// dedupe remembers the last max applied usage commits, per workspace and request. It makes a repeated Commit of the same request a no-op
// for the life of the process; across processes the exactly-once guarantee of the consumer inbox of the caller applies (see PR note).
type dedupe struct {
	mu    sync.Mutex
	seen  map[string]bool
	order []string
	max   int
}

func newDedupe(max int) *dedupe { return &dedupe{seen: map[string]bool{}, max: max} }

func dedupeID(ws uuid.UUID, key string) string { return tenantcache.Key(ws, "trusage", key) }

// claim returns true for the first caller of (ws, key) and false for every later one until forget or eviction.
func (d *dedupe) claim(ws uuid.UUID, key string) bool {
	id := dedupeID(ws, key)
	if tenantcache.Guard(id) != nil {
		return false
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.seen[id] {
		return false
	}
	d.seen[id] = true
	d.order = append(d.order, id)
	if len(d.order) > d.max {
		delete(d.seen, d.order[0])
		d.order = d.order[1:]
	}
	return true
}

// forget undoes claim after a failed write, so the retry is applied.
func (d *dedupe) forget(ws uuid.UUID, key string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	id := dedupeID(ws, key)
	delete(d.seen, id)
	if i := slices.Index(d.order, id); i >= 0 {
		d.order = slices.Delete(d.order, i, i+1)
	}
}
