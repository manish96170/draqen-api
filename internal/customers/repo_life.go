package customers

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

func (PgStore) Life(ctx context.Context, q db.Querier, c Customer, op LifeOp) (Customer, error) {
	var row pgx.Row
	switch op {
	case LifeArchive:
		row = q.QueryRow(ctx, sqlLifeArchive, c.WorkspaceID, c.ID, c.Version)
	case LifeRestore:
		row = q.QueryRow(ctx, sqlLifeRestore, c.WorkspaceID, c.ID, c.Version)
	default:
		row = q.QueryRow(ctx, sqlLifeDelete, c.WorkspaceID, c.ID, c.Version)
	}
	out, err := scanRow(row)
	if errors.Is(err, pgx.ErrNoRows) {
		return out, NotFound()
	}
	return out, err
}

func (PgStore) ActiveMembers(ctx context.Context, q db.Querier, ws, customer uuid.UUID) (bool, error) {
	return one(ctx, q, false, sqlActiveMembers, ws, customer)
}

func (PgStore) LockShare(ctx context.Context, q db.Querier, ws, customer uuid.UUID) (Customer, error) {
	c, err := scanRow(q.QueryRow(ctx, sqlLockShare, ws, customer))
	if errors.Is(err, pgx.ErrNoRows) {
		return c, NotFound()
	}
	return c, err
}
