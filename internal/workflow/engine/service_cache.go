package engine

import (
	"sync"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/tenantcache"
)

const maxCacheEntries = 20000

type cacheEntry struct {
	epoch int64
	gen   uint64
	val   any
}

// cache is the process cache of F06 8.2. Every entry is valid for the config_epochs.workflow_epoch it was read under (the epoch is read before
// each use) and for the generation of its workspace; Invalidate bumps the generation (workspace.config_changed events). Keys are tenantcache keys.
type cache struct {
	mu  sync.Mutex
	m   map[string]cacheEntry
	gen map[string]uint64
}

func newCache() *cache { return &cache{m: map[string]cacheEntry{}, gen: map[string]uint64{}} }

func wsGenKey(ws uuid.UUID) string { return tenantcache.Key(ws, "workflow") }

func (c *cache) generation(ws uuid.UUID) uint64 {
	k := wsGenKey(ws)
	if tenantcache.Guard(k) != nil {
		return 0
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.gen[k]
}

func (c *cache) get(ws uuid.UUID, epoch int64, kind string, parts ...string) (any, bool) {
	k := tenantcache.Key(ws, "workflow:"+kind, parts...)
	if tenantcache.Guard(k) != nil {
		return nil, false
	}
	gk := wsGenKey(ws)
	if tenantcache.Guard(gk) != nil {
		return nil, false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	e, ok := c.m[k]
	if !ok || e.epoch != epoch || e.gen != c.gen[gk] {
		return nil, false
	}
	return e.val, true
}

// put stores val unless the workspace was invalidated since gen was read (a load that began before Invalidate must not publish).
func (c *cache) put(ws uuid.UUID, epoch int64, gen uint64, val any, kind string, parts ...string) {
	k := tenantcache.Key(ws, "workflow:"+kind, parts...)
	gk := wsGenKey(ws)
	if tenantcache.Guard(k) != nil || tenantcache.Guard(gk) != nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.gen[gk] != gen {
		return
	}
	if _, exists := c.m[k]; !exists && len(c.m) >= maxCacheEntries {
		clear(c.m)
	}
	c.m[k] = cacheEntry{epoch: epoch, gen: gen, val: val}
}

func (c *cache) invalidate(ws uuid.UUID) {
	gk := wsGenKey(ws)
	if tenantcache.Guard(gk) != nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.gen[gk]++
}
