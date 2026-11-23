package visibility

import (
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/authz"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

const (
	memoTTL = 60 * time.Second // hard cap, as the authz caches
	memoMax = 8192
)

// ActorContext is the memoised per-actor input of the layers (the "security.actor_context" of 01 4.4): the member snapshot, the teams
// the actor may see and every team of the workspace (soft-deleted ones included, so "all teams" is never claimed by mistake).
type ActorContext struct {
	Snap    *authz.ActorSnapshot
	Visible []uuid.UUID
	All     []uuid.UUID
	RoleIDs []uuid.UUID
	// Admin is the acting admin of a view-as request (never memoised): its restrictions apply to every target, whatever its member type.
	Admin *ActorContext
}

type memoKey struct {
	ws, user uuid.UUID
	ep       reqctx.Epochs
}

type memoEntry struct {
	v     *ActorContext
	until time.Time
}

// memo is keyed by the epoch pair of the transaction, so a roles or authz bump is a miss; an entry also ends at the earliest membership
// or assignment expiry and after memoTTL, and Invalidate fences loads that started before it.
type memo struct {
	mu   sync.Mutex
	m    map[memoKey]memoEntry
	gen  uint64
	hits int
}

func (c *memo) get(k memoKey, now time.Time) (*ActorContext, uint64, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if e, ok := c.m[k]; ok && now.Before(e.until) {
		c.hits++
		return e.v, c.gen, true
	}
	delete(c.m, k)
	return nil, c.gen, false
}

func (c *memo) put(k memoKey, v *ActorContext, gen uint64, now time.Time) {
	if k.ep.Roles == 0 || k.ep.Subject == 0 || v.Snap.Epochs != k.ep {
		return
	}
	until := now.Add(memoTTL)
	note := func(t *time.Time) {
		if t != nil && t.Before(until) {
			until = *t
		}
	}
	note(v.Snap.ExpiresAt)
	for _, a := range v.Snap.Assignments {
		note(a.ExpiresAt)
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if gen != c.gen || !now.Before(until) {
		return
	}
	if len(c.m) >= memoMax {
		for key, e := range c.m {
			if !now.Before(e.until) {
				delete(c.m, key)
			}
		}
		if len(c.m) >= memoMax {
			return
		}
	}
	if c.m == nil {
		c.m = map[memoKey]memoEntry{}
	}
	c.m[k] = memoEntry{v, until}
}

func (c *memo) drop(match func(memoKey) bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.gen++
	for k := range c.m {
		if match(k) {
			delete(c.m, k)
		}
	}
}

// Invalidate drops every entry of ws (the epoch-bump subscriber reaches it through an interface{ Invalidate(uuid.UUID) } assertion) (roles_epoch bump); a load in flight does not publish afterwards.
func (c *composer) Invalidate(ws uuid.UUID) { c.memo.drop(func(k memoKey) bool { return k.ws == ws }) }

// InvalidateActor drops the entries of one member (authz_epoch bump).
func (c *composer) InvalidateActor(ws, user uuid.UUID) {
	c.memo.drop(func(k memoKey) bool { return k.ws == ws && k.user == user })
}
