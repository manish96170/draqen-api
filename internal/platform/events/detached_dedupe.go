package events

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"sync"
	"sync/atomic"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
	"github.com/manish96170/draqen-api/internal/platform/tenantcache"
)

type dedupeEntry struct {
	until     time.Time
	fp        [32]byte
	committed bool
	done      chan struct{}
}

type claim struct {
	key string
	e   *dedupeEntry
}

// dedupeSet is bounded (dedupeMax) and expiring (dedupeTTL). An entry is pending while its first attempt runs and committed only after the
// commit; a concurrent repeat waits for the outcome and retries when the first failed. A repeat counts only when its request fingerprint equals
// the validated, committed one. When full of live entries it stops suppressing (owner decision, see the PR). It is per process.
type dedupeSet struct {
	mu   sync.Mutex
	seen map[string]*dedupeEntry
}

func (s *dedupeSet) claim(ctx context.Context, ev Event) (claim, bool, error) {
	if ev.IdempotencyKey == "" {
		return claim{}, false, nil
	}
	raw, merr := json.Marshal(ev)
	if merr != nil {
		return claim{}, false, nil
	}
	fp := sha256.Sum256(raw)
	key := dedupeKey(ctx, ev)
	if key == "" {
		return claim{}, false, nil
	}
	for {
		now := clock.From(ctx).Now()
		s.mu.Lock()
		e, ok := s.seen[key]
		if ok && !now.Before(e.until) && e.committed {
			delete(s.seen, key)
			ok = false
		}
		switch {
		case ok && e.fp != fp:
			s.mu.Unlock()
			return claim{}, false, nil
		case ok && e.committed:
			s.mu.Unlock()
			return claim{}, true, nil
		case ok:
			s.mu.Unlock()
			wctx, cancel := context.WithTimeout(ctx, detachedTimeout)
			select {
			case <-e.done:
				cancel()
			case <-wctx.Done():
				cancel()
				return claim{}, false, errTimeout
			}
			continue
		}
		if len(s.seen) >= dedupeMax {
			for k, o := range s.seen {
				if o.committed && !now.Before(o.until) {
					delete(s.seen, k)
				}
			}
		}
		if len(s.seen) >= dedupeMax {
			s.mu.Unlock()
			return claim{}, false, nil
		}
		ne := &dedupeEntry{fp: fp, done: make(chan struct{})}
		s.seen[key] = ne
		s.mu.Unlock()
		return claim{key: key, e: ne}, false, nil
	}
}

func (s *dedupeSet) finish(ctx context.Context, c claim, ok bool) {
	if c.e == nil {
		return
	}
	s.mu.Lock()
	if ok {
		c.e.committed, c.e.until = true, clock.From(ctx).Now().Add(dedupeTTL)
	} else if s.seen[c.key] == c.e {
		delete(s.seen, c.key)
	}
	s.mu.Unlock()
	close(c.e.done)
}

var dedupeCur atomic.Pointer[dedupeSet]

// dedupeSets returns the process-wide set, created on first use. Every key is built by tenantcache.Key, so an entry is always scoped to one workspace.
func dedupeSets() *dedupeSet {
	if s := dedupeCur.Load(); s != nil {
		return s
	}
	dedupeCur.CompareAndSwap(nil, &dedupeSet{seen: map[string]*dedupeEntry{}})
	return dedupeCur.Load()
}

func clearDedupe() { dedupeCur.Store(&dedupeSet{seen: map[string]*dedupeEntry{}}) }

// dedupeKey is empty when the caller carries no workspace: such an event is never suppressed.
func dedupeKey(ctx context.Context, ev Event) string {
	var ws uuid.UUID
	if a, ok := reqctx.ActorFrom(ctx); ok {
		ws = a.WorkspaceID
	}
	if k := tenantcache.Key(ws, "events.dedupe", ev.Type, ev.IdempotencyKey); !tenantcache.IsErrorKey(k) {
		return k
	}
	return ""
}
