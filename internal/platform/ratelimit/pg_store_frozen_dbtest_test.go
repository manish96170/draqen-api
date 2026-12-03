//go:build dbtest

package ratelimit_test

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/manish96170/draqen-api/internal/platform/ratelimit"
	"github.com/manish96170/draqen-api/internal/platform/ratelimit/storetest"
)

// frozen gives the storetest cases a clock they can set. The definer functions read the database clock and take no time argument, so the
// fixture keeps every bucket's updated_at one day ahead (the definer never moves it back and a negative age leaks nothing) and applies the
// leak of a SetNow step itself, as the superuser. The store under test is untouched: it still runs on the real roles through the real
// definer functions. A separate test (TestRealClockLeaks) proves the unfrozen database clock does leak.
type frozen struct {
	e    env
	mu   sync.Mutex
	seen time.Time
}

func (f *frozen) freeze(t testing.TB) {
	f.e.exec(t, `UPDATE rate_limit_buckets SET updated_at = now() + interval '1 day'`)
}

func (f *frozen) setNow(t testing.TB, now time.Time) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.seen.IsZero() {
		f.seen = now
		return
	}
	if now.After(f.seen) {
		f.e.exec(t, `UPDATE rate_limit_buckets SET level = greatest(0, level - leak_per_s * $1)`, now.Sub(f.seen).Seconds())
		f.seen = now
	}
}

type frozenStore struct {
	ratelimit.Store
	f *frozen
	t testing.TB
}

func (s frozenStore) Merge(ctx context.Context, d []ratelimit.Delta) ([]ratelimit.Merged, error) {
	m, err := s.Store.Merge(ctx, d)
	s.f.freeze(s.t)
	return m, err
}

func TestPgStorePassesConformance(t *testing.T) {
	storetest.Run(t, func(t *testing.T) storetest.Env {
		e := startPG(t)
		f := &frozen{e: e}
		st, fp := e.store(t)
		return storetest.Env{
			Store:  frozenStore{st, f, t},
			Reopen: func() ratelimit.Store { s, _ := e.store(t); return frozenStore{s, f, t} },
			SetNow: func(now time.Time) { f.setNow(t, now) },
			Lose:   func() { fp.set(true, false) },
			Rows:   func() []ratelimit.UsageRow { return usageRows(t, e) },
		}
	})
}
