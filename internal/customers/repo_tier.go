package customers

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
	"github.com/manish96170/draqen-api/internal/platform/sqlb"
	"github.com/manish96170/draqen-api/internal/platform/visibility"
)

func scanTier(row pgx.Row) (TierRow, error) {
	var t TierRow
	err := row.Scan(&t.ID, &t.WorkspaceID, &t.Key, &t.Name, &t.Color, &t.SortKey, &t.SLAPolicyID, &t.SLACalendarID, &t.IsDefault, &t.ArchivedAt, &t.Version, &t.CreatedAt, &t.UpdatedAt)
	return t, err
}

func (PgStore) LockTiers(ctx context.Context, q db.Querier, ws uuid.UUID) error {
	_, err := q.Exec(ctx, sqlLockTiers, TierLockKey(ws))
	return err
}

func (PgStore) TiersList(ctx context.Context, q db.Querier, ws uuid.UUID, archived bool) ([]TierRow, error) {
	rows, err := q.Query(ctx, sqlTiersList, ws, archived)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []TierRow{}
	for rows.Next() {
		t, err := scanTier(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// TierCounts counts what the lists show: customers the composed predicate lets through, not merged away, not archived.
func (PgStore) TierCounts(ctx context.Context, q db.Querier, vis visibility.Composer, actor reqctx.Actor) (map[uuid.UUID]int, error) {
	comp, err := vis.Compose(ctx, q, visibility.Request{Actor: actor, Atom: AtomRead, Entity: "customer", Alias: "c", Mode: visibility.Count})
	if err != nil {
		return nil, err
	}
	if comp.DenyAll {
		return nil, forbidden()
	}
	stmt, args := sqlb.Bind(frag(func(b *sqlb.Builder) string {
		return "SELECT c.tier_id, count(*) FROM customers c WHERE " + comp.Where.Write(b) +
			" AND c.merged_into_customer_id IS NULL AND c.archived_at IS NULL AND c.tier_id IS NOT NULL GROUP BY c.tier_id"
	}), 1)
	rows, err := q.Query(ctx, stmt, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[uuid.UUID]int{}
	for rows.Next() {
		var id uuid.UUID
		var n int
		if err = rows.Scan(&id, &n); err != nil {
			return nil, err
		}
		out[id] = n
	}
	return out, rows.Err()
}

func (PgStore) TierByRef(ctx context.Context, q db.Querier, ws uuid.UUID, ref string, lock bool) (TierRow, error) {
	var id *uuid.UUID
	if u, err := uuid.Parse(ref); err == nil {
		id = &u
	}
	var row pgx.Row
	if lock {
		row = q.QueryRow(ctx, sqlTierByRefLock, ws, id, ref)
	} else {
		row = q.QueryRow(ctx, sqlTierByRef, ws, id, ref)
	}
	t, err := scanTier(row)
	if errors.Is(err, pgx.ErrNoRows) {
		return t, TierNotFound()
	}
	return t, err
}

func (PgStore) TierDefault(ctx context.Context, q db.Querier, ws uuid.UUID) (*TierRow, error) {
	t, err := scanTier(q.QueryRow(ctx, sqlTierDefault, ws))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	return &t, err
}

func (PgStore) TierLastKey(ctx context.Context, q db.Querier, ws uuid.UUID) (string, error) {
	return one(ctx, q, "", sqlTierLast, ws)
}

func (PgStore) TierGap(ctx context.Context, q db.Querier, ws, before, self uuid.UUID) (lo, hi string, ok bool, err error) {
	err = q.QueryRow(ctx, sqlTierGap, ws, before, self).Scan(&hi, &lo)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", "", false, nil
	}
	return lo, hi, err == nil, err
}

func (PgStore) TierClearDefault(ctx context.Context, q db.Querier, ws, keep uuid.UUID) (*TierRow, error) {
	t, err := scanTier(q.QueryRow(ctx, sqlTierClearDefault, ws, keep))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	return &t, err
}

func (PgStore) PolicyUsable(ctx context.Context, q db.Querier, ws, id uuid.UUID) (bool, error) {
	return one(ctx, q, false, sqlPolicyOK, ws, id)
}

func (PgStore) CalendarUsable(ctx context.Context, q db.Querier, ws, id uuid.UUID) (bool, error) {
	return one(ctx, q, false, sqlCalendarOK, ws, id)
}

// TierInsert writes the row; an existing key (a unique index refused it) is TierKeyTaken.
func (PgStore) TierInsert(ctx context.Context, q db.Querier, t TierRow) (TierRow, error) {
	out, err := scanTier(q.QueryRow(ctx, sqlTierInsert, t.ID, t.WorkspaceID, t.Key, t.Name, t.Color, t.SortKey, t.SLAPolicyID, t.SLACalendarID, t.IsDefault))
	if errors.Is(err, pgx.ErrNoRows) {
		return out, TierKeyTaken()
	}
	return out, err
}

func (PgStore) TierSave(ctx context.Context, q db.Querier, t TierRow) (TierRow, error) {
	out, err := scanTier(q.QueryRow(ctx, sqlTierSave, t.WorkspaceID, t.ID, t.Name, t.Color, t.SortKey, t.SLAPolicyID, t.SLACalendarID, t.IsDefault, t.Version))
	if errors.Is(err, pgx.ErrNoRows) {
		return out, TierNotFound()
	}
	return out, err
}

func (PgStore) TierArchive(ctx context.Context, q db.Querier, t TierRow) (TierRow, error) {
	out, err := scanTier(q.QueryRow(ctx, sqlTierArchive, t.WorkspaceID, t.ID, t.Version))
	if errors.Is(err, pgx.ErrNoRows) {
		return out, TierNotFound()
	}
	return out, err
}

func (PgStore) TierCustomerCount(ctx context.Context, q db.Querier, ws, tier uuid.UUID) (int, error) {
	return one(ctx, q, 0, sqlTierCount, ws, tier)
}

func (PgStore) TierMoveCustomers(ctx context.Context, q db.Querier, ws, from, to uuid.UUID) (int, error) {
	tag, err := q.Exec(ctx, sqlTierMove, ws, from, to)
	return int(tag.RowsAffected()), err
}
