package translation

import (
	"context"
	"errors"

	"github.com/google/uuid"
)

// Cache is the per-segment translation cache (F24 8.6, RULE-19). idleDays is the workspace setting cache_idle_days: 0 switches the cache
// off (no read, no write), n>0 serves only entries hit within the last n days (the TTL of an entry is refreshed by every hit).
type Cache struct {
	store CacheStore
	lim   Limits
	hits  *hitBuffer
}

// NewCache wraps store; a zero Limits value means DefaultLimits.
func NewCache(store CacheStore, lim Limits) (*Cache, error) {
	if store == nil {
		return nil, errors.New("translation: cache needs a store")
	}
	if lim == (Limits{}) {
		lim = DefaultLimits
	}
	return &Cache{store: store, lim: lim, hits: newHitBuffer()}, nil
}

// Get returns the entries found for keys, in batches of MaxBatch. Every returned entry counts as a hit (buffered, see FlushHits).
func (c *Cache) Get(ctx context.Context, ws uuid.UUID, idleDays int, keys [][32]byte) (map[[32]byte]CacheEntry, error) {
	out := map[[32]byte]CacheEntry{}
	if idleDays <= 0 || len(keys) == 0 {
		return out, nil
	}
	for _, chunk := range chunks(distinct(keys), MaxBatch) {
		got, err := c.store.GetMany(ctx, ws, chunk, idleDays)
		if err != nil {
			return nil, err
		}
		for k, e := range got {
			out[k] = e
			c.hits.add(ws, k, 1)
		}
	}
	return out, nil
}

// Put stores entries and returns how many were written. Entries over the size caps and entries without text are skipped. A
// glossary_applied=false entry never replaces a final one (the store keeps the final row).
func (c *Cache) Put(ctx context.Context, ws uuid.UUID, idleDays int, entries []CacheEntry) (int, error) {
	if idleDays <= 0 {
		return 0, nil
	}
	ok := make([]CacheEntry, 0, len(entries))
	for _, e := range merge(entries) {
		if e.TranslatedText != "" && c.lim.fits(e) {
			ok = append(ok, e)
		}
	}
	for _, chunk := range chunks(ok, MaxBatch) {
		if err := c.store.Put(ctx, ws, chunk); err != nil {
			return 0, err
		}
	}
	return len(ok), nil
}

// DroppedHits is how many buffered hit counters were dropped because the buffer was full.
func (c *Cache) DroppedHits() int64 {
	c.hits.mu.Lock()
	defer c.hits.mu.Unlock()
	return c.hits.dropped
}

// FlushHits writes the buffered hit counts, MaxBatch keys per call. A failed batch is put back so the next flush retries it.
func (c *Cache) FlushHits(ctx context.Context) error {
	var first error
	for ws, m := range c.hits.drain() {
		keys := make([][32]byte, 0, len(m))
		for k := range m {
			keys = append(keys, k)
		}
		for _, chunk := range chunks(keys, MaxBatch) {
			part := make(map[[32]byte]int, len(chunk))
			for _, k := range chunk {
				part[k] = m[k]
			}
			if err := c.store.Touch(ctx, ws, part); err != nil {
				for k, n := range part {
					c.hits.add(ws, k, n)
				}
				if first == nil {
					first = err
				}
			}
		}
	}
	return first
}

// Purge deletes up to limit entries of ws idle for idleDays (0 = every entry: the cache was switched off).
func (c *Cache) Purge(ctx context.Context, ws uuid.UUID, idleDays, limit int) (int, error) {
	if idleDays < 0 || limit <= 0 {
		return 0, ErrBadPurge
	}
	return c.store.Purge(ctx, ws, idleDays, limit)
}

// merge keeps one entry per key; a final entry beats a glossary_applied=false one, otherwise the later wins.
func merge(in []CacheEntry) []CacheEntry {
	idx := map[[32]byte]int{}
	var out []CacheEntry
	for _, e := range in {
		i, seen := idx[e.Key]
		switch {
		case !seen:
			idx[e.Key] = len(out)
			out = append(out, e)
		case e.Final() || !out[i].Final():
			out[i] = e
		}
	}
	return out
}

func distinct(keys [][32]byte) [][32]byte {
	seen := make(map[[32]byte]bool, len(keys))
	out := make([][32]byte, 0, len(keys))
	for _, k := range keys {
		if !seen[k] {
			seen[k] = true
			out = append(out, k)
		}
	}
	return out
}

func chunks[T any](s []T, n int) [][]T {
	var out [][]T
	for len(s) > n {
		out = append(out, s[:n])
		s = s[n:]
	}
	if len(s) > 0 {
		out = append(out, s)
	}
	return out
}
