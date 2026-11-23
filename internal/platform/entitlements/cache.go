package entitlements

import (
	"context"
	"reflect"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/obs"
)

// Source loads the layers of one workspace (reads of workspace_plans, plan_entitlements, overrides, licence, add-ons, registry).
type Source interface {
	Load(ctx context.Context, ws uuid.UUID) (Snapshot, error)
}

// Epochs is the config epoch of a workspace (bumped by plan.changed, entitlement.changed, license.updated on every instance).
// It must be cheap (process-local); an error denies.
type Epochs interface {
	Epoch(ctx context.Context, ws uuid.UUID) (int64, error)
}

const (
	DefaultTTL = 30 * time.Second
	MaxTTL     = 60 * time.Second // RULE-17
	maxEntries = 10000
)

// Deps are all required except Metrics, Errors, TTL (default 30 s, cap 60 s) and Jitter (default derived from the workspace id, in [0,1)).
type Deps struct {
	Source  Source
	Epochs  Epochs
	Clock   clock.Clock
	Metrics obs.Metrics
	Errors  Renderer
	TTL     time.Duration
	Jitter  func(ws uuid.UUID) float64
}

type entry struct {
	c     *compiled
	epoch int64
	until time.Time
}

// cache holds one compiled snapshot per workspace. An entry is valid only for the config epoch it was loaded under AND until its
// expiry, so a TTL alone never keeps a revoked entitlement alive. The fence makes a load that began before Invalidate unable to publish.
type cache struct {
	mu    sync.Mutex
	m     map[uuid.UUID]entry
	fence uint64
	max   int
}

func newCache(max int) *cache { return &cache{m: map[uuid.UUID]entry{}, max: max} }

func (c *cache) get(ws uuid.UUID, epoch int64, now time.Time) (*compiled, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	e, ok := c.m[ws]
	if !ok {
		return nil, false
	}
	if e.epoch != epoch || !now.Before(e.until) {
		delete(c.m, ws)
		return nil, false
	}
	return e.c, true
}

func (c *cache) fenceNow() uint64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.fence
}

func (c *cache) put(ws uuid.UUID, v *compiled, epoch int64, now, until time.Time, fence uint64) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if fence != c.fence {
		return
	}
	if _, exists := c.m[ws]; !exists && len(c.m) >= c.max {
		for k, e := range c.m {
			if !now.Before(e.until) {
				delete(c.m, k)
			}
		}
		for k := range c.m {
			if len(c.m) < c.max {
				break
			}
			delete(c.m, k)
		}
	}
	c.m[ws] = entry{c: v, epoch: epoch, until: until}
}

func (c *cache) invalidate(ws uuid.UUID) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.fence++
	if ws == uuid.Nil {
		c.m = map[uuid.UUID]entry{}
		return
	}
	delete(c.m, ws)
}

func isNil(v any) bool {
	if v == nil {
		return true
	}
	r := reflect.ValueOf(v)
	return r.Kind() == reflect.Pointer && r.IsNil()
}
