package tenantkms

import (
	"strconv"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/tenantcache"
)

// MaxDEKTTL is the longest time a plain data key stays in memory (F00 16.2: cached in memory <= 5 min). MaxCacheEntries bounds the map.
const (
	MaxDEKTTL       = 5 * time.Minute
	MaxCacheEntries = 1024
)

type entry struct {
	ws  uuid.UUID
	key []byte
	exp time.Time
}

// dekCache holds plain data keys. Every key goes through tenantcache.Guard, so an error key is refused on reads and writes.
type dekCache struct {
	mu sync.Mutex
	m  map[string]entry
}

func cacheKey(ws uuid.UUID, gen int, epoch int64) string {
	return tenantcache.Key(ws, "dek", genText(gen), strconv.FormatInt(epoch, 10))
}

func (c *dekCache) get(k string, now time.Time) ([]byte, bool, error) {
	if err := tenantcache.Guard(k); err != nil {
		return nil, false, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	e, ok := c.m[k]
	if !ok {
		return nil, false, nil
	}
	if !now.Before(e.exp) {
		clear(e.key)
		delete(c.m, k)
		return nil, false, nil
	}
	return append([]byte(nil), e.key...), true, nil
}

func (c *dekCache) put(k string, ws uuid.UUID, key []byte, exp, now time.Time) error {
	if err := tenantcache.Guard(k); err != nil {
		return err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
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
	c.m[k] = entry{ws: ws, key: append([]byte(nil), key...), exp: exp}
	return nil
}

// wipe zeroes and drops every cached key of ws.
func (c *dekCache) wipe(ws uuid.UUID) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for k, e := range c.m {
		if e.ws == ws {
			clear(e.key)
			delete(c.m, k)
		}
	}
}
