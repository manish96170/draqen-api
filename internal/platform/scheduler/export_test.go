package scheduler

import (
	"context"
	"time"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

// Lead exposes the leader step to the external dbtest package.
func Lead(ctx context.Context, q db.DB, t Tick, slot time.Time) (bool, error) {
	return lead(ctx, q, t, slot)
}

func ResetForTest() {
	reg.mu.Lock()
	reg.ticks = map[string]Tick{}
	reg.mu.Unlock()
}

func Republish(ctx context.Context, q db.DB, send Dispatcher) error { return republish(ctx, q, send) }
