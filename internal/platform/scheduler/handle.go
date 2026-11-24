package scheduler

import (
	"context"
	"fmt"
	"sync/atomic"
	"time"

	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/db"
)

type binding struct{ p atomic.Pointer[db.DB] }

var bound = &binding{}

// Bind sets the database Handle uses (Lambda mode; Run binds its own). Additive: Handle has no DB parameter.
func Bind(q db.DB) {
	if q == nil {
		bound.p.Store(nil)
		return
	}
	c := q
	bound.p.Store(&c)
}

// slotOf maps a due time to its cadence slot, so a redelivered or jittered due time names the same ledger row.
func slotOf(t Tick, due time.Time) time.Time { return due.UTC().Truncate(t.Cadence) }

// Handle is the Lambda scheduler entry. An unknown name, a zero due time or a due time more than one cadence ahead of the clock is an
// error (never a silent skip); a slot that ran, or whose leader is another instance, returns nil.
func Handle(ctx context.Context, name string, due time.Time) error {
	t, ok := lookup(name)
	if !ok {
		return fmt.Errorf("%w: %q", ErrUnknownTick, name)
	}
	if due.IsZero() || due.After(clock.From(ctx).Now().Add(t.Cadence)) {
		return fmt.Errorf("%w: %q", ErrBadDue, name)
	}
	p := bound.p.Load()
	if p == nil {
		return ErrNotBound
	}
	_, err := leadFn(ctx, *p, t, slotOf(t, due))
	return err
}
