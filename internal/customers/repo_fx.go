package customers

import (
	"context"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

var _ FXStore = PgStore{}

// FXLockKey is the advisory-lock key of the FX table of a workspace.
func FXLockKey(ws uuid.UUID) string { return "customers.fx:" + ws.String() }

func (PgStore) LockFX(ctx context.Context, q db.Querier, ws uuid.UUID) error {
	_, err := q.Exec(ctx, sqlFXLock, "customers.fx:"+ws.String())
	return err
}

func (PgStore) LockFXShared(ctx context.Context, q db.Querier, ws uuid.UUID) error {
	_, err := q.Exec(ctx, sqlFXLockShared, "customers.fx:"+ws.String())
	return err
}

func (PgStore) FXMissing(ctx context.Context, q db.Querier, ws uuid.UUID, base string, have []string, limit int) ([]string, error) {
	rows, err := q.Query(ctx, sqlFXMissing, ws, base, nonNilStrings(have), limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var c string
		if err = rows.Scan(&c); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

func (PgStore) FXMissingCount(ctx context.Context, q db.Querier, ws uuid.UUID, base string, have []string) (int, error) {
	return one(ctx, q, 0, sqlFXMissingCount, ws, base, nonNilStrings(have))
}

func (PgStore) RebaseBatch(ctx context.Context, q db.Querier, ws uuid.UUID, version string, limit int) ([]RebaseRow, error) {
	rows, err := q.Query(ctx, sqlRebaseBatch, ws, version, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []RebaseRow
	for rows.Next() {
		var r RebaseRow
		if err = rows.Scan(&r.ID, &r.ARRCents, &r.Currency); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (PgStore) RebasePending(ctx context.Context, q db.Querier, ws uuid.UUID, version string) (int, error) {
	return one(ctx, q, 0, sqlRebasePending, ws, version)
}

func (PgStore) RebaseApply(ctx context.Context, q db.Querier, ws uuid.UUID, version string, ids []uuid.UUID, bases []*int64) error {
	_, err := q.Exec(ctx, sqlRebaseApply, ws, version, ids, bases)
	return err
}

func (PgStore) CustomerLive(ctx context.Context, q db.Querier, ws, id uuid.UUID) (bool, error) {
	return one(ctx, q, false, sqlCustomerLive, ws, id)
}

func (PgStore) HealthEnabled(ctx context.Context, q db.Querier, ws uuid.UUID) (bool, error) {
	return one(ctx, q, false, sqlHealthEnabled, ws)
}
