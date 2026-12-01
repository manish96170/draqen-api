package scheduler

import (
	"context"
	"time"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

// Lead exposes the leader step to the external dbtest package.
func (s *Scheduler) Lead(ctx context.Context, t Tick, slot time.Time) (bool, error) {
	return s.leadSlot(ctx, t, slot)
}

func Republish(ctx context.Context, q db.DB, send Dispatcher) error {
	return q.WithTx(ctx, db.TxOptions{System: true}, func(ctx context.Context, tx db.Tx) error {
		return republish(context.WithValue(ctx, txKey{}, tx), tx, send)
	})
}
