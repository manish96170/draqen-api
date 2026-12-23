package customers

import (
	"context"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

func (PgStore) TierMoveBatch(ctx context.Context, q db.Querier, ws, from, to uuid.UUID, limit int) ([]Customer, error) {
	rows, err := q.Query(ctx, sqlTierMoveLive, ws, from, to, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Customer
	for rows.Next() {
		c, err := scanRow(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

func (PgStore) TierMoveDeleted(ctx context.Context, q db.Querier, ws, from, to uuid.UUID) (int, error) {
	tag, err := q.Exec(ctx, sqlTierMoveGone, ws, from, to)
	return int(tag.RowsAffected()), err
}
