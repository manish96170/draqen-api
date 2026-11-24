package ratelimit

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/entitlements"
)

// Override is one rate_limit_overrides row (06 13.9). Kind is workspace, user, oauth_app, api_key or oauth_grant; api_key matches Subject.KeyID
// (B05) and oauth_grant (no enforcement path at launch) never matches.
type Override struct {
	Kind, Subject        string
	Multiplier           *float64
	Requests, Complexity *int64
	Endpoints            map[string]int64 // "GET /v1/issues" -> requests per hour
	ExpiresAt            *time.Time
}

// OverrideSource loads the overrides of one workspace; a read error denies the request (a restriction may not be read) and a metric is counted.
type OverrideSource interface {
	Overrides(ctx context.Context, ws uuid.UUID) ([]Override, error)
}

// Multipliers gives the plan multiplier api.rate_multiplier (Free 1, Pro 1, Plus 2, Enterprise 5, Internal 10).
type Multipliers interface {
	Multiplier(ctx context.Context, ws uuid.UUID) (float64, error)
}

type entMultiplier struct{ e entitlements.Service }

// EntitlementMultiplier reads api.rate_multiplier through the entitlement service (U18); a missing, unlimited or below-1 value is 1.
func EntitlementMultiplier(e entitlements.Service) Multipliers { return entMultiplier{e} }

func (m entMultiplier) Multiplier(ctx context.Context, ws uuid.UUID) (float64, error) {
	if n, limited := m.e.Limit(ctx, ws, "api.rate_multiplier"); limited && n >= 1 {
		return float64(n), nil
	}
	return 1, nil
}

// InvalidationEvents are the events after which the boot code (U23) must call Engine.Invalidate for the workspace of the event.
var InvalidationEvents = []string{"rate_limit_override.set", "rate_limit_override.removed", "plan.changed", "entitlement.changed"}

var errStaleLoad = errors.New("ratelimit: overrides changed while loading")

type cached struct {
	ovs  []Override
	mult float64
	at   time.Time
}

// loadState fences the loads of one workspace that are in flight; it exists only while one is, so it adds no standing memory.
type loadState struct {
	n   int
	gen uint64 // bumped by Invalidate; a load is fresh only if it ends on the generation it began on, whatever other loads did (R2-B02)
}

// ovCache holds the overrides and the plan multiplier per workspace for OverrideTTL, at most MaxOverrideCache workspaces (expired entries are
// dropped first). Invalidate drops the entry and advances the generation of every load already in flight: such a load is retried and, if it cannot finish
// unmarked, the request is denied, so a revoked or downgraded limit is never used after the event (B11). expires_at is judged at read time.
type ovCache struct {
	mu    sync.Mutex
	m     map[uuid.UUID]cached
	loads map[uuid.UUID]*loadState
}

func (e *Engine) Invalidate(ws uuid.UUID) {
	e.oc.mu.Lock()
	delete(e.oc.m, ws)
	if l := e.oc.loads[ws]; l != nil {
		l.gen++
	}
	e.oc.mu.Unlock()
}

func (e *Engine) loadOverrides(ctx context.Context, ws uuid.UUID, now time.Time) (cached, error) {
	for try := 0; try < 3; try++ {
		e.oc.mu.Lock()
		if c, ok := e.oc.m[ws]; ok && now.Sub(c.at) < e.cfg.OverrideTTL {
			e.oc.mu.Unlock()
			return c, nil
		}
		l := e.oc.loads[ws]
		if l == nil {
			l = &loadState{}
			e.oc.loads[ws] = l
		}
		l.n++
		gen := l.gen
		e.oc.mu.Unlock()
		c, err := e.fetch(ctx, ws, now)
		e.oc.mu.Lock()
		l.n--
		fresh := l.gen == gen
		if l.n == 0 {
			delete(e.oc.loads, ws)
		}
		if err == nil && fresh {
			e.storeLocked(ws, c, now)
		}
		e.oc.mu.Unlock()
		if err != nil {
			return cached{}, err
		}
		if fresh {
			return c, nil
		}
	}
	return cached{}, errStaleLoad
}

func (e *Engine) storeLocked(ws uuid.UUID, c cached, now time.Time) {
	if len(e.oc.m) >= e.cfg.MaxOverrideCache {
		for k, v := range e.oc.m {
			if now.Sub(v.at) >= e.cfg.OverrideTTL {
				delete(e.oc.m, k)
			}
		}
		for k := range e.oc.m {
			if len(e.oc.m) < e.cfg.MaxOverrideCache {
				break
			}
			delete(e.oc.m, k)
		}
	}
	e.oc.m[ws] = c
}

func (e *Engine) fetch(ctx context.Context, ws uuid.UUID, now time.Time) (cached, error) {
	ctx, cancel := context.WithTimeout(ctx, e.cfg.StoreTimeout)
	defer cancel()
	c := cached{mult: 1, at: now}
	if e.cfg.Plans != nil {
		m, err := e.cfg.Plans.Multiplier(ctx, ws)
		if err != nil || !(m >= 1 && m <= maxMultiplier) {
			e.count(ctx, "ratelimit.plan_read_failed")
			return c, errors.New("ratelimit: plan multiplier unavailable or out of range")
		}
		c.mult = m
	}
	if e.cfg.Overrides != nil {
		ovs, err := e.cfg.Overrides.Overrides(ctx, ws)
		if err != nil {
			e.count(ctx, "ratelimit.override_read_failed")
			return c, err
		}
		c.ovs = ovs
	}
	return c, nil
}
