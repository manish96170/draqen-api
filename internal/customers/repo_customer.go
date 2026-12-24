package customers

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

// PgStore is the Postgres Store.
type PgStore struct{}

var _ Store = PgStore{}

func one[T any](ctx context.Context, q db.Querier, zero T, sql string, args ...any) (T, error) {
	err := q.QueryRow(ctx, sql, args...).Scan(&zero)
	if errors.Is(err, pgx.ErrNoRows) {
		var none T
		return none, nil
	}
	return zero, err
}

func (PgStore) DefaultTier(ctx context.Context, q db.Querier, ws uuid.UUID) (*uuid.UUID, error) {
	var id uuid.UUID
	err := q.QueryRow(ctx, sqlDefaultTier, ws).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	return &id, err
}

func (PgStore) TierUsable(ctx context.Context, q db.Querier, ws, tier uuid.UUID) (bool, error) {
	return one(ctx, q, false, sqlTierUsable, ws, tier)
}

func (PgStore) OwnerInternal(ctx context.Context, q db.Querier, ws, user uuid.UUID) (bool, error) {
	return one(ctx, q, false, sqlOwnerOK, ws, user)
}

func (PgStore) LockCreate(ctx context.Context, q db.Querier, ws uuid.UUID) error {
	_, err := q.Exec(ctx, sqlLockCreate, CreateLockKey(ws))
	return err
}

func (PgStore) CountCounted(ctx context.Context, q db.Querier, ws uuid.UUID) (int64, error) {
	return one(ctx, q, int64(0), sqlCountCounted, ws)
}

func (PgStore) NameTaken(ctx context.Context, q db.Querier, ws uuid.UUID, name string, self uuid.UUID) (bool, error) {
	return one(ctx, q, false, sqlNameTaken, ws, name, self)
}

func (PgStore) SlugsTaken(ctx context.Context, q db.Querier, ws uuid.UUID, cands []string, self uuid.UUID) (map[string]bool, error) {
	rows, err := q.Query(ctx, sqlSlugsTaken, ws, cands, self)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]bool{}
	for rows.Next() {
		var s string
		if err = rows.Scan(&s); err != nil {
			return nil, err
		}
		out[s] = true
	}
	return out, rows.Err()
}

func (PgStore) Insert(ctx context.Context, q db.Querier, c Customer) (Customer, bool, error) {
	js, text := descArgs(c.Description)
	out, err := scanRow(q.QueryRow(ctx, sqlInsert, c.ID, c.WorkspaceID, c.Name, c.Slug, c.Status, c.TierID, c.OrganizationID, c.OwnerID, js, text,
		c.WebsiteURL, c.ContractPlan, c.ContractStart, c.ContractEnd, c.ARRCents, c.Currency, c.ARRBaseCents, c.ARRBaseFX))
	if errors.Is(err, pgx.ErrNoRows) {
		return Customer{}, false, nil
	}
	return out, err == nil, err
}

func (PgStore) Lookup(ctx context.Context, q db.Querier, ws uuid.UUID, ref string) (Customer, error) {
	var id *uuid.UUID
	if u, err := uuid.Parse(ref); err == nil {
		id = &u
	}
	c, err := scanRow(q.QueryRow(ctx, sqlLookup, ws, id, ref))
	if errors.Is(err, pgx.ErrNoRows) {
		return c, NotFound()
	}
	return c, err
}

func (PgStore) GetForUpdate(ctx context.Context, q db.Querier, ws uuid.UUID, ref string) (Customer, error) {
	var id *uuid.UUID
	if u, err := uuid.Parse(ref); err == nil {
		id = &u
	}
	c, err := scanRow(q.QueryRow(ctx, sqlGetLock, ws, id, ref))
	if errors.Is(err, pgx.ErrNoRows) {
		return c, NotFound()
	}
	return c, err
}

// Update writes the whole row of c (the service built it from the locked row) and bumps the version; the version of the locked row is the guard.
func (PgStore) Update(ctx context.Context, q db.Querier, c Customer) (Customer, error) {
	js, text := descArgs(c.Description)
	out, err := scanRow(q.QueryRow(ctx, sqlUpdate, c.WorkspaceID, c.ID, c.Name, c.Slug, c.Status, c.TierID, c.OwnerID, js, text, c.WebsiteURL, c.LogoFileID,
		c.ContractPlan, c.ContractStart, c.ContractEnd, c.ARRCents, c.Currency, c.ARRBaseCents, c.ARRBaseFX, c.SLAPolicyID, c.SLACalendarID, c.Version))
	if errors.Is(err, pgx.ErrNoRows) {
		return out, NotFound()
	}
	return out, err
}
