package events

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

// Sweep relays every row older than olderThan (tick-outbox, 5 s) until a full cycle over all workspaces relays none, or ctx ends, and returns
// how many were relayed. A blocked page (a workspace whose oldest row is in back-off) does not end the sweep: it has its own cursor and goes on
// to the next page. An error is returned with the count so far, never hidden behind a zero.
func (r *PGRelay) Sweep(ctx context.Context, olderThan time.Duration) (int, error) {
	if err := r.gate.admit(ctx, r.cfg.DB, db.TxOptions{Placement: r.cfg.Placement}); err != nil {
		return 0, err
	}
	total, cycle, after := 0, 0, uuid.Nil
	for ctx.Err() == nil {
		n, next, err := r.passFrom(ctx, olderThan, after)
		total, cycle, after = total+n, cycle+n, next
		if err != nil {
			return total, err
		}
		if after == uuid.Nil {
			if cycle == 0 {
				return total, nil
			}
			cycle = 0
		}
	}
	return total, ctx.Err()
}
