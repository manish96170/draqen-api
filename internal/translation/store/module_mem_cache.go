package store

import (
	"context"
	"encoding/hex"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/tenantcache"
	"github.com/manish96170/draqen-api/internal/translation"
)

type memEntry struct {
	ws  uuid.UUID
	e   translation.CacheEntry
	hit time.Time
	n   int
}

// MemCache is an in-memory translation.CacheStore with the semantics of PgCache (workspace scoping, idle days, marker replacement).
type MemCache struct {
	mu   sync.Mutex
	clk  clock.Clock
	rows map[string]*memEntry
}

var _ translation.CacheStore = (*MemCache)(nil)

func NewMemCache(clk clock.Clock) *MemCache { return &MemCache{clk: clk, rows: map[string]*memEntry{}} }

func memKey(ws uuid.UUID, k [32]byte) string {
	return tenantcache.Key(ws, "trcache", hex.EncodeToString(k[:]))
}

func (m *MemCache) live(r *memEntry, idleDays int) bool {
	return r.hit.After(m.clk.Now().Add(-time.Duration(idleDays) * 24 * time.Hour))
}

func (m *MemCache) GetMany(_ context.Context, ws uuid.UUID, keys [][32]byte, idleDays int) (map[[32]byte]translation.CacheEntry, error) {
	if len(keys) > translation.MaxBatch {
		return nil, ErrBatch
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	out := map[[32]byte]translation.CacheEntry{}
	for _, k := range keys {
		if r := m.rows[memKey(ws, k)]; r != nil && m.live(r, idleDays) {
			out[k] = r.e
		}
	}
	return out, nil
}

func (m *MemCache) Put(_ context.Context, ws uuid.UUID, entries []translation.CacheEntry) error {
	if len(entries) > translation.MaxBatch {
		return ErrBatch
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, e := range entries {
		id := memKey(ws, e.Key)
		if old := m.rows[id]; old != nil && old.e.GlossaryApplied {
			continue
		}
		m.rows[id] = &memEntry{ws: ws, e: e, hit: m.clk.Now()}
	}
	return nil
}

func (m *MemCache) Touch(_ context.Context, ws uuid.UUID, hits map[[32]byte]int) error {
	if len(hits) > translation.MaxBatch {
		return ErrBatch
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	for k, n := range hits {
		if r := m.rows[memKey(ws, k)]; r != nil {
			r.n, r.hit = r.n+n, m.clk.Now()
		}
	}
	return nil
}

func (m *MemCache) Purge(_ context.Context, ws uuid.UUID, idleDays, limit int) (int, error) {
	if idleDays < 0 || limit <= 0 {
		return 0, translation.ErrBadPurge
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	n := 0
	for id, r := range m.rows {
		if n < limit && r.ws == ws && !m.live(r, idleDays) {
			delete(m.rows, id)
			n++
		}
	}
	return n, nil
}

// Hits returns the hit count stored for key (tests).
func (m *MemCache) Hits(ws uuid.UUID, k [32]byte) int {
	m.mu.Lock()
	defer m.mu.Unlock()
	if r := m.rows[memKey(ws, k)]; r != nil {
		return r.n
	}
	return 0
}
