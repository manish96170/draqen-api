package tenantkms

import (
	"errors"
	"strconv"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/tenantcache"
)

// MaxDEKTTL and MaxCacheEntries are UNAPPROVED EXTRAS (owner question). MaxDEKTTL is the longest time a plain data key stays in memory (F00 16.2: cached in memory <= 5 min). MaxCacheEntries bounds the map.
const (
	MaxDEKTTL       = 5 * time.Minute
	MaxCacheEntries = 1024
)

type entry struct {
	ws      uuid.UUID
	key     []byte
	exp     time.Time
	checked time.Time
}

var errFenced = errors.New("tenantkms: workspace cache fenced")

// dekCache holds plain data keys. Every key goes through tenantcache.Guard, so an error key is refused on reads and writes.
type dekCache struct {
	mu    sync.Mutex
	m     map[string]entry
	fence map[uuid.UUID]uint64
}

func cacheKey(ws uuid.UUID, gen int, epoch int64, kek string) string {
	return tenantcache.Key(ws, "dek", genText(gen), strconv.FormatInt(epoch, 10), kek)
}

// token is the fence value a loader reads before it starts; put refuses it once wipe moved the value.
func (c *dekCache) token(ws uuid.UUID) uint64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.fence[ws]
}

// touch records a successful revalidation of k at now.
func (c *dekCache) touch(k string, now time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if e, ok := c.m[k]; ok {
		e.checked = now
		c.m[k] = e
	}
}

// sweep zeroes and drops every expired key, whether or not anything reads the cache.
func (c *dekCache) sweep(now time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for k, e := range c.m {
		if !now.Before(e.exp) {
			clear(e.key)
			delete(c.m, k)
		}
	}
}

func (c *dekCache) get(k string, now time.Time) ([]byte, time.Time, bool, error) {
	if err := tenantcache.Guard(k); err != nil {
		return nil, time.Time{}, false, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	e, ok := c.m[k]
	if !ok {
		return nil, time.Time{}, false, nil
	}
	if !now.Before(e.exp) {
		clear(e.key)
		delete(c.m, k)
		return nil, time.Time{}, false, nil
	}
	return append([]byte(nil), e.key...), e.checked, true, nil
}

func (c *dekCache) put(k string, ws uuid.UUID, key []byte, exp, now time.Time, tok uint64) error {
	if err := tenantcache.Guard(k); err != nil {
		return err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.fence[ws] != tok {
		return errFenced
	}
	if c.m == nil {
		c.m = map[string]entry{}
	}
	for ek, e := range c.m {
		if !now.Before(e.exp) {
			clear(e.key)
			delete(c.m, ek)
		}
	}
	for ek, e := range c.m {
		if len(c.m) < MaxCacheEntries {
			break
		}
		clear(e.key)
		delete(c.m, ek)
	}
	if old, ok := c.m[k]; ok {
		clear(old.key)
	}
	c.m[k] = entry{ws: ws, key: append([]byte(nil), key...), exp: exp, checked: now}
	return nil
}

// wipe zeroes and drops every cached key of ws and fences loads that started earlier.
func (c *dekCache) wipe(ws uuid.UUID) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.fence == nil {
		c.fence = map[uuid.UUID]uint64{}
	}
	c.fence[ws]++
	for k, e := range c.m {
		if e.ws == ws {
			clear(e.key)
			delete(c.m, k)
		}
	}
}
