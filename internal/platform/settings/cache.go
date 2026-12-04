package settings

import (
	"context"
	"encoding/json"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/tenantcache"
)

// EpochFunc reads the settings epoch of a workspace (config_epochs.settings_epoch, 03 3.31) before every cache use; BumpFunc raises it in the
// writing transaction after the domain rows (lock-order step 7). An error from EpochFunc denies the read; nothing is served from the cache then.
// Plain function types (not interfaces) so U21's config engine can pass its own without a fake in testkit.
type (
	EpochFunc func(ctx context.Context, ws uuid.UUID) (int64, error)
	BumpFunc  func(ctx context.Context, tx db.Tx, ws uuid.UUID) error
)

// LocalEpochs is the process-local epoch pair (Epoch, Bump) used while no durable settings epoch exists (no config_epochs table is migrated yet; owner question).
// Bump takes effect only when the transaction commits, so a rollback leaves no mark; other instances converge through the TTL (RULE-17 style
// cap of 60 s) and the events-config consumer that calls Engine.Invalidate.
type LocalEpochs struct {
	mu sync.Mutex
	m  map[uuid.UUID]int64
}

func NewLocalEpochs() *LocalEpochs { return &LocalEpochs{m: map[uuid.UUID]int64{}} }

func (l *LocalEpochs) Epoch(_ context.Context, ws uuid.UUID) (int64, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.m[ws], nil
}

func (l *LocalEpochs) Bump(_ context.Context, tx db.Tx, ws uuid.UUID) error {
	tx.OnCommit(func(context.Context) {
		l.mu.Lock()
		l.m[ws]++
		l.mu.Unlock()
	})
	return nil
}

const (
	DefaultTTL = 30 * time.Second
	MaxTTL     = 60 * time.Second
	maxEntries = 10000
	maxUsers   = 256
)

type row struct {
	scope  string
	id     uuid.UUID
	value  json.RawMessage
	locked bool
}

// wsMap is every non-user row of one workspace, grouped by key (one query); user rows are loaded per user and kept up to maxUsers.
type wsMap struct {
	rows map[Key][]row
	// shareable: read by a read committed statement, so any transaction may use it (an older snapshot must not leave its own transaction)
	shareable bool
	mu        sync.Mutex
	users     map[uuid.UUID]map[Key][]row
}

type cacheEntry struct {
	m     *wsMap
	epoch int64
	until time.Time
}

// cache holds one wsMap per workspace under a tenantcache key. An entry is valid for the epoch it was read under and until its expiry; the fence
// stops a load that began before Invalidate from publishing.
type cache struct {
	mu      sync.Mutex
	m       map[string]cacheEntry
	fence   uint64
	flights map[flightKey]*flight
	wait    int
}

func newCache() *cache { return &cache{m: map[string]cacheEntry{}, flights: map[flightKey]*flight{}} }

func wsKey(ws uuid.UUID) string { return tenantcache.Key(ws, "settings") }

func (c *cache) get(ws uuid.UUID, epoch int64, now time.Time) (*wsMap, bool) {
	k := wsKey(ws)
	if tenantcache.Guard(k) != nil {
		return nil, false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	e, ok := c.m[k]
	if ok && (e.epoch != epoch || !now.Before(e.until)) {
		delete(c.m, k)
		ok = false
	}
	return e.m, ok
}

func (c *cache) fenceNow() uint64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.fence
}

func (c *cache) put(ws uuid.UUID, m *wsMap, epoch int64, until time.Time, fence uint64) {
	k := wsKey(ws)
	if tenantcache.Guard(k) != nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if fence != c.fence {
		return
	}
	if _, exists := c.m[k]; !exists && len(c.m) >= maxEntries {
		clear(c.m)
	}
	c.m[k] = cacheEntry{m: m, epoch: epoch, until: until}
}

func (c *cache) invalidate(ws uuid.UUID) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.fence++
	if ws == uuid.Nil {
		clear(c.m)
		return
	}
	if k := wsKey(ws); tenantcache.Guard(k) == nil {
		delete(c.m, k)
	}
}
