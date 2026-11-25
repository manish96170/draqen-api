package events

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

// pass relays the instance rows, then up to PerPass workspaces. A workspace that fails does not stop the others; every error is returned.
func (r *PGRelay) pass(ctx context.Context, older time.Duration) (int, error) {
	r.mu.Lock()
	after := r.cursor
	r.mu.Unlock()
	n, next, err := r.passFrom(ctx, older, after)
	r.mu.Lock()
	r.cursor = next
	r.mu.Unlock()
	return n, err
}

// passFrom is one pass starting after the workspace id after; next is where the following pass starts (uuid.Nil: the cursor wrapped, every
// workspace was examined once).
func (r *PGRelay) passFrom(ctx context.Context, older time.Duration, after uuid.UUID) (int, uuid.UUID, error) {
	wss, next, paused, err := r.claim(ctx, after)
	if err != nil || paused {
		return 0, uuid.Nil, err
	}
	total, errs := 0, []error(nil)
	for _, ws := range append([]uuid.UUID{uuid.Nil}, wss...) {
		n, err := r.relayScope(ctx, ws, older)
		total += n
		errs = append(errs, err)
	}
	return total, next, errors.Join(errs...)
}

// claim reads workspace ids only (system role, R2-O7), round robin after the cursor.
func (r *PGRelay) claim(ctx context.Context, after uuid.UUID) (wss []uuid.UUID, next uuid.UUID, paused bool, err error) {
	err = r.cfg.DB.WithTx(ctx, db.TxOptions{System: true, ReadOnly: true, Placement: r.cfg.Placement}, func(ctx context.Context, tx db.Tx) error {
		wss = nil
		if e := sqlRow(ctx, tx, pausedSQL, r.cfg.Name).Scan(&paused); e != nil || paused {
			return e
		}
		return sqlRows(ctx, tx, claimSQL, []any{after, r.cfg.PerPass}, func(rows pgx.Rows) error {
			var ws uuid.UUID
			if e := rows.Scan(&ws); e != nil {
				return e
			}
			wss = append(wss, ws)
			return nil
		})
	})
	if err != nil {
		return nil, uuid.Nil, false, failure("claim", err)
	}
	if len(wss) == r.cfg.PerPass {
		next = wss[len(wss)-1]
	}
	return wss, next, paused, nil
}
