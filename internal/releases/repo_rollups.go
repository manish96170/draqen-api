package releases

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

// RollupStore is the table access of the counters rollup.
type RollupStore interface {
	// VersionsOf resolves the live versions of the workspace that an event touches: the hints that exist, and the fix versions of the issues. At most limit.
	VersionsOf(ctx context.Context, q db.Querier, ws uuid.UUID, hints, issues []uuid.UUID, limit int) ([]uuid.UUID, error)
	// Recompute rewrites the stored counters of one version from its live fix links. It reports whether a counter changed; a missing version is false.
	Recompute(ctx context.Context, q db.Querier, ws, version uuid.UUID) (changed bool, err error)
	// Page lists up to size live version ids of the workspace after the id (keyset), for the reconcile.
	Page(ctx context.Context, q db.Querier, ws, after uuid.UUID, size int) ([]uuid.UUID, error)
}

// PgRollups is the Postgres RollupStore.
type PgRollups struct{}

var _ RollupStore = PgRollups{}

func (PgRollups) VersionsOf(ctx context.Context, q db.Querier, ws uuid.UUID, hints, issues []uuid.UUID, limit int) ([]uuid.UUID, error) {
	rows, err := q.Query(ctx, sqlRollupResolve, ws, nonNil(hints), nonNil(issues), limit)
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

// Recompute locks the version row, then recomputes in a statement of its own: that statement's snapshot is taken after every earlier recompute of the
// version committed, so a slow job never writes older data over a newer count.
func (PgRollups) Recompute(ctx context.Context, q db.Querier, ws, version uuid.UUID) (bool, error) {
	var locked uuid.UUID
	if err := q.QueryRow(ctx, sqlRollupLock, ws, version).Scan(&locked); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return false, nil
		}
		return false, err
	}
	tag, err := q.Exec(ctx, sqlRollupSet, ws, version)
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() > 0, nil
}

func (PgRollups) Page(ctx context.Context, q db.Querier, ws, after uuid.UUID, size int) ([]uuid.UUID, error) {
	rows, err := q.Query(ctx, sqlRollupPage, ws, after, size)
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

func nonNil(ids []uuid.UUID) []uuid.UUID {
	if ids == nil {
		return []uuid.UUID{}
	}
	return ids
}
