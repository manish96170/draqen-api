package scheduler

import (
	"context"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/db"
)

var pollEvery = time.Second

// Run is the container-mode ticker: one goroutine per registered tick, so a slow or failing tick never delays another. Each goroutine
// fires the current cadence slot once (the missed slots of a stopped process are not replayed: ticks sweep due rows). It returns when ctx
// ends. No registered tick or no database is an error.
func Run(ctx context.Context, q db.DB) error {
	if q == nil {
		return ErrNotBound
	}
	ts := all()
	if len(ts) == 0 {
		return ErrNoTicks
	}
	Bind(q)
	var wg sync.WaitGroup
	for _, t := range ts {
		wg.Add(1)
		go func() { defer wg.Done(); loop(ctx, q, t) }()
	}
	wg.Wait()
	return nil
}

func loop(ctx context.Context, q db.DB, t Tick) {
	var last time.Time
	poll := min(pollEvery, t.Cadence)
	timer := time.NewTimer(0)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
		}
		if slot := slotOf(t, clock.From(ctx).Now()); slot.After(last) {
			last = slot
			if _, err := fire(ctx, q, t, slot); err != nil {
				slog.WarnContext(ctx, "scheduler: tick failed", "tick", t.Name, "err_type", fmt.Sprintf("%T", err))
			}
		}
		timer.Reset(poll)
	}
}

func fire(ctx context.Context, q db.DB, t Tick, slot time.Time) (bool, error) {
	return leadFn(ctx, q, t, slot)
}
