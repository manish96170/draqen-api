package authz

import (
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

// MaxTTL is the hard cap of every cache entry (ADR-008 security notes, F00 2.2): never configurable above it.
const MaxTTL = 60 * time.Second

const (
	maxWorkspaces = 4096
	maxActors     = 200000
)

type wsKey struct {
	ws    uuid.UUID
	roles int64
}

type actorKey struct {
	ws, user uuid.UUID
	ep       reqctx.Epochs
}

type planKey struct {
	actorKey
	atom, cred string
}

type timed[T any] struct {
	v   T
	exp time.Time
}

// cache is process-local. Entries are keyed by the epoch pair, so an entry is only ever served to a transaction whose pair equals it.
// gens detects an Invalidate that ran while a load was in flight: such a result is returned to its caller but never stored.
type cache struct {
	mu     sync.Mutex
	ws     map[wsKey]timed[*wsIndex]
	actors map[actorKey]timed[*ActorSnapshot]
	plans  map[planKey]timed[*plan]
	wsGen  map[uuid.UUID]uint64
	acGen  map[[2]uuid.UUID]uint64
}

func newCache() *cache {
	return &cache{ws: map[wsKey]timed[*wsIndex]{}, actors: map[actorKey]timed[*ActorSnapshot]{}, plans: map[planKey]timed[*plan]{},
		wsGen: map[uuid.UUID]uint64{}, acGen: map[[2]uuid.UUID]uint64{}}
}

type gens struct{ ws, ac uint64 }

func get[K comparable, T any](c *cache, m map[K]timed[T], k K, now time.Time) (T, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	e, ok := m[k]
	if ok && !now.Before(e.exp) {
		delete(m, k)
		ok = false
	}
	return e.v, ok
}

func put[K comparable, T any](c *cache, m map[K]timed[T], max int, g gens, ws, user uuid.UUID, k K, v T, now time.Time) {
	putUntil(c, m, max, g, ws, user, k, v, now, time.Time{})
}

// putUntil is put with an earlier hard expiry (the first expiring grant, membership or elevation behind v); zero means none.
func putUntil[K comparable, T any](c *cache, m map[K]timed[T], max int, g gens, ws, user uuid.UUID, k K, v T, now, until time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if g.ws != c.wsGen[ws] || g.ac != c.acGen[[2]uuid.UUID{ws, user}] {
		return
	}
	if len(m) >= max {
		clear(m)
	}
	exp := now.Add(MaxTTL)
	if !until.IsZero() && until.Before(exp) {
		exp = until
	}
	m[k] = timed[T]{v, exp}
}

func (c *cache) gens(ws, user uuid.UUID) gens {
	c.mu.Lock()
	defer c.mu.Unlock()
	return gens{c.wsGen[ws], c.acGen[[2]uuid.UUID{ws, user}]}
}

func (c *cache) invalidate(ws uuid.UUID) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.wsGen[ws]++
	for k := range c.ws {
		if k.ws == ws {
			delete(c.ws, k)
		}
	}
	for k := range c.actors {
		if k.ws == ws {
			delete(c.actors, k)
		}
	}
	for k := range c.plans {
		if k.ws == ws {
			delete(c.plans, k)
		}
	}
}

func (c *cache) invalidateActor(ws, user uuid.UUID) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.acGen[[2]uuid.UUID{ws, user}]++
	for k := range c.actors {
		if k.ws == ws && k.user == user {
			delete(c.actors, k)
		}
	}
	for k := range c.plans {
		if k.ws == ws && k.user == user {
			delete(c.plans, k)
		}
	}
}
