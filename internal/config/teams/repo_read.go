package teams

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/fracindex"
)

// PgStore is the PostgreSQL Store.
type PgStore struct{}

var _ Store = PgStore{}

func scanTeam(r pgx.Row) (t Team, err error) {
	err = r.Scan(&t.ID, &t.WorkspaceID, &t.Key, &t.Name, &t.Description, &t.Icon, &t.Color, &t.SortKey, &t.IsPrivate, &t.ParentTeamID, &t.OrganizationID,
		&t.KeyLockedAt, &t.ArchivedAt, &t.DeletedAt, &t.CreatedByID, &t.CreatedAt, &t.UpdatedAt, &t.Version)
	if errors.Is(err, pgx.ErrNoRows) {
		return Team{}, ErrNotFound
	}
	return t, err
}

func (PgStore) Get(ctx context.Context, q db.Querier, ws, id uuid.UUID, mode LockMode) (Team, error) {
	switch mode {
	case LockNone:
		return scanTeam(q.QueryRow(ctx, sqlGet, ws, id))
	case LockShare:
		return scanTeam(q.QueryRow(ctx, sqlLockShared, ws, id))
	case LockNoKey:
		return scanTeam(q.QueryRow(ctx, sqlLockWeak, ws, id))
	case LockUpdate:
		return scanTeam(q.QueryRow(ctx, sqlLockStrong, ws, id))
	}
	return Team{}, ErrNotFound
}

func (PgStore) IsMember(ctx context.Context, q db.Querier, ws, user, team uuid.UUID) (ok bool, err error) {
	err = q.QueryRow(ctx, sqlMember, ws, user, team).Scan(&ok)
	return ok, err
}

func (PgStore) NextSortKey(ctx context.Context, q db.Querier, ws uuid.UUID, parent *uuid.UUID) (string, error) {
	var last *string
	if err := q.QueryRow(ctx, sqlNextSort, ws, parent).Scan(&last); err != nil {
		return "", err
	}
	lo := ""
	if last != nil {
		lo = *last
	}
	return fracindex.TryBetween(lo, "")
}

func (PgStore) AliasCount(ctx context.Context, q db.Querier, ws, team uuid.UUID) (n int, err error) {
	err = q.QueryRow(ctx, sqlAliasCount, ws, team).Scan(&n)
	return n, err
}

func (PgStore) KeyKnown(ctx context.Context, q db.Querier, ws uuid.UUID, key string) (ok bool, err error) {
	err = q.QueryRow(ctx, sqlKeyKnown, ws, key).Scan(&ok)
	return ok, err
}

func (PgStore) KeyLocked(ctx context.Context, q db.Querier, ws, id uuid.UUID) (live, locked bool, err error) {
	err = q.QueryRow(ctx, sqlKeyLocked, ws, id).Scan(&locked)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, false, nil
	}
	return err == nil, locked, err
}
