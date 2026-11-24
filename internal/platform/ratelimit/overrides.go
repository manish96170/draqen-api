package ratelimit

import (
	"context"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/entitlements"
	"github.com/manish96170/draqen-api/internal/platform/tenantcache"
)

// Override is one rate_limit_overrides row (06 13.9). Kind is workspace, user, oauth_app, api_key or oauth_grant; api_key (the limiter sees
// no key id) and oauth_grant (no enforcement path at launch) never match.
type Override struct {
	Kind, Subject        string
	Multiplier           *float64
	Requests, Complexity *int64
	Endpoints            map[string]int64 // "GET /v1/issues" -> requests per hour
	ExpiresAt            *time.Time
}

// OverrideSource loads the overrides of one workspace; a read error never loosens a limit (the defaults apply and a metric is counted).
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

type cached struct {
	ovs  []Override
	mult float64
	at   time.Time
}

// ovCache holds the overrides and the plan multiplier per workspace for OverrideTTL. It is dropped by Invalidate, which the boot code calls on
// the events rate_limit_override.set, rate_limit_override.removed, plan.changed and entitlement.changed; a load that started before an
// Invalidate is never stored (generation check), and expires_at is judged at read time, so a revoked or expired override cannot outlive
// the TTL and never outlives its event.
type ovCache struct {
	mu  sync.Mutex
	m   map[string]cached
	gen map[uuid.UUID]uint64
}

func (e *Engine) Invalidate(ws uuid.UUID) {
	e.oc.mu.Lock()
	delete(e.oc.m, tenantcache.Key(ws, "ratelimit", "overrides"))
	e.oc.gen[ws]++
	e.oc.mu.Unlock()
}

func (e *Engine) loadOverrides(ctx context.Context, ws uuid.UUID, now time.Time) cached {
	key := tenantcache.Key(ws, "ratelimit", "overrides")
	e.oc.mu.Lock()
	if c, ok := e.oc.m[key]; ok && now.Sub(c.at) < e.cfg.OverrideTTL {
		e.oc.mu.Unlock()
		return c
	}
	gen := e.oc.gen[ws]
	e.oc.mu.Unlock()
	c := cached{mult: 1, at: now}
	ok := true
	if e.cfg.Plans != nil {
		if m, err := e.cfg.Plans.Multiplier(ctx, ws); err != nil || !(m >= 1) {
			ok = false
			e.count(ctx, "ratelimit.plan_read_failed")
		} else {
			c.mult = m
		}
	}
	if e.cfg.Overrides != nil {
		if ovs, err := e.cfg.Overrides.Overrides(ctx, ws); err != nil {
			ok = false
			e.count(ctx, "ratelimit.override_read_failed")
		} else {
			c.ovs = ovs
		}
	}
	e.oc.mu.Lock()
	if ok && e.oc.gen[ws] == gen {
		e.oc.m[key] = c
	}
	e.oc.mu.Unlock()
	return c
}

type effective struct {
	lim       Limits
	endpoints map[string]int64
}

// effective applies the plan multiplier, then overrides: a workspace multiplier replaces the plan multiplier, and a user or oauth_app row
// replaces it again and may set absolute hourly numbers (absolute numbers are not multiplied). Invalid values (non-positive) are ignored.
func (e *Engine) effective(ctx context.Context, s Subject, now time.Time) (effective, bool) {
	base, ok := e.cfg.Defaults[s.Kind]
	if !ok || base.Requests <= 0 {
		return effective{}, false
	}
	if s.Workspace == uuid.Nil {
		return effective{lim: base}, true
	}
	c := e.loadOverrides(ctx, s.Workspace, now)
	mult, req, cx := c.mult, float64(base.Requests), float64(base.Complexity)
	ep := map[string]int64{}
	subject := strings.SplitN(s.ID, ":", 2)[0]
	for pass := 0; pass < 2; pass++ {
		for _, o := range c.ovs {
			if o.ExpiresAt != nil && !o.ExpiresAt.After(now) || (pass == 0) != (o.Kind == "workspace") || !o.matches(s, subject) {
				continue
			}
			if o.Multiplier != nil && *o.Multiplier > 0 {
				mult = *o.Multiplier
			}
			for k, v := range o.Endpoints {
				if v > 0 {
					ep[k] = v
				}
			}
		}
	}
	req, cx = req*mult, cx*mult
	for _, o := range c.ovs {
		if o.ExpiresAt != nil && !o.ExpiresAt.After(now) || o.Kind == "workspace" || !o.matches(s, subject) {
			continue
		}
		if o.Requests != nil && *o.Requests > 0 {
			req = float64(*o.Requests)
		}
		if o.Complexity != nil && *o.Complexity > 0 && base.Complexity > 0 {
			cx = float64(*o.Complexity)
		}
	}
	return effective{lim: Limits{int64(req), int64(cx)}, endpoints: ep}, true
}

func (o Override) matches(s Subject, subject string) bool {
	switch o.Kind {
	case "workspace":
		return true
	case "user":
		return (s.Kind == "user" || s.Kind == "app_user") && o.Subject == s.ID
	case "oauth_app":
		return s.Kind == "oauth_app" && o.Subject == subject
	}
	return false
}
