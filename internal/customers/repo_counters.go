package customers

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

// RefreshResult is the outcome of one customer refresh.
type RefreshResult int

const (
	RefreshUnchanged RefreshResult = iota // the counters already matched
	RefreshUpdated
	RefreshMissing // no live customer
	RefreshLocked  // skipped: another transaction holds the row; retry later
)

// refreshTx is the lock-then-recompute pair of one customer on the querier of a READ COMMITTED transaction. LOCK ORDER: the customer row only (no FX
// lock, no tier locks, no creators' lock). The recompute is a LATER statement, so it takes a fresh snapshot after the lock was granted.
func refreshTx(ctx context.Context, q db.Querier, ws, id uuid.UUID) (RefreshResult, error) {
	rows, err := q.Query(ctx, sqlCounterLock, ws, id)
	if err != nil {
		return RefreshMissing, err
	}
	locked := rows.Next()
	rows.Close()
	if err = rows.Err(); err != nil {
		return RefreshMissing, err
	}
	if !locked {
		var live bool
		if err = q.QueryRow(ctx, sqlCounterLive, ws, id).Scan(&live); err != nil {
			return RefreshMissing, err
		}
		if live {
			return RefreshLocked, nil
		}
		return RefreshMissing, nil
	}
	tag, err := q.Exec(ctx, sqlCounterRefresh, ws, id)
	if err != nil {
		return RefreshMissing, err
	}
	if tag.RowsAffected() > 0 {
		return RefreshUpdated, nil
	}
	return RefreshUnchanged, nil
}

// BumpLastActivity raises last_activity_at monotonically: an older value never lowers it. It touches neither version nor counters and emits nothing.
func BumpLastActivity(ctx context.Context, q db.Querier, ws, id uuid.UUID, at time.Time) (bool, error) {
	tag, err := q.Exec(ctx, sqlCounterActivity, ws, id, at.UTC())
	return err == nil && tag.RowsAffected() > 0, err
}

func uuidsOf(ctx context.Context, q db.Querier, sql string, args ...any) ([]uuid.UUID, error) {
	rows, err := q.Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []uuid.UUID
	for rows.Next() {
		var id uuid.UUID
		if err = rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

// lockAndRecompute locks the ids that are free (SKIP LOCKED), recomputes exactly those in a later statement and returns the ids that were locked by others
// and how many rows changed.
func lockAndRecompute(ctx context.Context, q db.Querier, ws uuid.UUID, ids []uuid.UUID) (skipped []uuid.UUID, repaired int64, err error) {
	held, err := uuidsOf(ctx, q, sqlReconcileLock, ws, ids)
	if err != nil {
		return nil, 0, err
	}
	live, err := uuidsOf(ctx, q, sqlReconcileLive, ws, ids)
	if err != nil {
		return nil, 0, err
	}
	have := make(map[uuid.UUID]bool, len(held))
	for _, id := range held {
		have[id] = true
	}
	for _, id := range live {
		if !have[id] {
			skipped = append(skipped, id)
		}
	}
	if len(held) == 0 {
		return skipped, 0, nil
	}
	tag, err := q.Exec(ctx, sqlReconcileApply, ws, held)
	if err != nil {
		return nil, 0, err
	}
	return skipped, tag.RowsAffected(), nil
}

// RefreshCustomerTx is RefreshCustomer on a transaction the caller owns (tests of heavy runs own the context and the transaction).
func RefreshCustomerTx(ctx context.Context, q db.Querier, ws, id uuid.UUID) (RefreshResult, error) {
	return refreshTx(ctx, q, ws, id)
}
