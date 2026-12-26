package customers

import (
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/clock"
)

// ScopeTTL bounds how long a cached CustomerScope lives when no explicit invalidation arrives (RULE-52).
const ScopeTTL = 60 * time.Second

// EffectiveMode is RULE-49: the customer's mode, else the workspace mode, else org; a member without a customer id is always own. Team-scope values never
// reach this function (the SettingsPort returns the workspace value only).
func EffectiveMode(customerMode *string, workspaceMode string, memberHasCustomer bool) string {
	if !memberHasCustomer {
		return "own"
	}
	if customerMode != nil && (*customerMode == "org" || *customerMode == "own") {
		return *customerMode
	}
	if workspaceMode == "org" || workspaceMode == "own" {
		return workspaceMode
	}
	return "org"
}

// ScopeOf is the CustomerScope of a stored customer.
func ScopeOf(c Customer, workspaceMode string) CustomerScope {
	return CustomerScope{Mode: EffectiveMode(c.VisibilityMode, workspaceMode, true), WorkspaceMode: workspaceMode, FilterVersion: c.VisibilityFilterVersion, Version: c.Version, HideLabelID: c.HideLabelID}
}

type scopeKey struct {
	ws, customer uuid.UUID
	version      int
}

type scopeEntry struct {
	sc  CustomerScope
	exp time.Time
}

// MemScopeCache is the in-process ScopeCache. The key holds the workspace id (two tenants never share an entry) and the customer row version, which every
// write of mode, filter, hide label or display moves, so a stale entry cannot be read after a local write; other processes rely on Invalidate (the event
// consumer, lane A) and the TTL.
type MemScopeCache struct {
	mu    sync.Mutex
	m     map[scopeKey]scopeEntry
	Clock clock.Clock
}

func (c *MemScopeCache) now() time.Time {
	if c.Clock != nil {
		return c.Clock.Now()
	}
	return clock.System().Now()
}

func (c *MemScopeCache) Get(ws, customer uuid.UUID, version int, workspaceMode string) (CustomerScope, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	k := scopeKey{ws, customer, version}
	e, ok := c.m[k]
	if ok && !c.now().Before(e.exp) {
		delete(c.m, k)
		ok = false
	}
	if !ok || e.sc.WorkspaceMode != workspaceMode { // a workspace mode flip is a miss; the next Put replaces the entry
		return CustomerScope{}, false
	}
	return e.sc, true
}

func (c *MemScopeCache) Put(ws, customer uuid.UUID, sc CustomerScope) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.m == nil {
		c.m = map[scopeKey]scopeEntry{}
	}
	now := c.now()
	for k, e := range c.m {
		if !now.Before(e.exp) {
			delete(c.m, k)
		}
	}
	c.m[scopeKey{ws, customer, sc.Version}] = scopeEntry{sc, now.Add(ScopeTTL)}
}

func (c *MemScopeCache) Invalidate(ws, customer uuid.UUID) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for k := range c.m {
		if k.ws == ws && k.customer == customer {
			delete(c.m, k)
		}
	}
}

func (c *MemScopeCache) InvalidateWorkspace(ws uuid.UUID) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for k := range c.m {
		if k.ws == ws {
			delete(c.m, k)
		}
	}
}

var _ ScopeCache = (*MemScopeCache)(nil)
