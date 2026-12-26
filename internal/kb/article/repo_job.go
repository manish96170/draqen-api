// kb:authoring

package article

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

var _ JobStore = PgStore{}

func (PgStore) Claim(ctx context.Context, q db.Querier, limit int) ([]DueRef, error) {
	rows, err := q.Query(ctx, sqlClaimDue, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []DueRef
	for rows.Next() {
		var d DueRef
		if err = rows.Scan(&d.WS, &d.ID); err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

func (PgStore) ScheduleState(ctx context.Context, q db.Querier, ws, id uuid.UUID) (s ScheduleState, err error) {
	err = q.QueryRow(ctx, sqlScheduleState, ws, id).Scan(&s.At, &s.By, &s.Attempts, &s.FirstDue)
	return s, missing(err)
}

func (PgStore) RetryLater(ctx context.Context, q db.Querier, ws, id uuid.UUID, at time.Time, attempts int, seen Observed) error {
	_, err := q.Exec(ctx, sqlRetryLater, ws, id, at, attempts, seen.At, seen.Attempts)
	return err
}

func (PgStore) EndStuck(ctx context.Context, q db.Querier, ws, id uuid.UUID, seen Observed) error {
	_, err := q.Exec(ctx, sqlEndStuck, ws, id, seen.At, seen.Attempts)
	return err
}

func (PgStore) ReviewDueOlder(ctx context.Context, q db.Querier, ws uuid.UUID, from, before time.Time) (n int, err error) {
	err = q.QueryRow(ctx, sqlReviewDueOlder, ws, from, before).Scan(&n)
	return n, err
}

func (PgStore) ReviewDue(ctx context.Context, q db.Querier, ws uuid.UUID, now, after time.Time, afterID uuid.UUID, limit int) ([]ReviewDueRow, error) {
	rows, err := q.Query(ctx, sqlReviewDue, ws, now, after, afterID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ReviewDueRow
	for rows.Next() {
		var r ReviewDueRow
		if err = rows.Scan(&r.ID, &r.OwnerID, &r.DueAt); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (PgStore) ReviewDueShare(ctx context.Context, q db.Querier, ws, id uuid.UUID) (r ReviewDueRow, found bool, err error) {
	err = q.QueryRow(ctx, sqlReviewDueShare, ws, id).Scan(&r.ID, &r.OwnerID, &r.DueAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return r, false, nil
	}
	return r, err == nil, err
}
