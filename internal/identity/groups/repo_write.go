package groups

import (
	"context"
	"errors"
	"slices"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

const (
	pgUnique = "23505"
	pgFK     = "23503"
)

// mapWrite turns the violations of a group write into the service errors: a unique violation is the live name; a foreign key violation on a member
// insert is the composite key that keeps group and member in one member type.
func mapWrite(err error, fk error) error {
	var pe *pgconn.PgError
	if !errors.As(err, &pe) {
		return err
	}
	switch pe.Code {
	case pgUnique:
		return ErrNameTaken
	case pgFK:
		return fk
	}
	return err
}

func (PgStore) Insert(ctx context.Context, q db.Querier, g Group) error {
	_, err := q.Exec(ctx, sqlInsert, g.ID, g.WorkspaceID, g.Name, g.Description, g.MemberType, g.Source, g.CustomerID)
	return mapWrite(err, err)
}

func (PgStore) Update(ctx context.Context, q db.Querier, ws, id uuid.UUID, version int, name string, desc *string) (bool, error) {
	tag, err := q.Exec(ctx, sqlUpdate, ws, id, version, name, desc)
	if err != nil {
		return false, mapWrite(err, err)
	}
	return tag.RowsAffected() == 1, nil
}

func (PgStore) Archive(ctx context.Context, q db.Querier, ws, id uuid.UUID) (bool, error) {
	tag, err := q.Exec(ctx, sqlArchive, ws, id)
	return err == nil && tag.RowsAffected() == 1, err
}

func (PgStore) RevokeAssignments(ctx context.Context, q db.Querier, ws, group uuid.UUID, by *uuid.UUID) ([]uuid.UUID, error) {
	return collect(ctx, q, sqlRevoke, ws, group, by)
}

func (PgStore) LiveAssignments(ctx context.Context, q db.Querier, ws, group uuid.UUID) (n int, err error) {
	err = q.QueryRow(ctx, sqlLiveAssigns, ws, group).Scan(&n)
	return n, err
}

func (PgStore) DeleteMembers(ctx context.Context, q db.Querier, ws, group uuid.UUID) ([]uuid.UUID, error) {
	return collect(ctx, q, sqlDeleteMembers, ws, group)
}

func (PgStore) AddMembers(ctx context.Context, q db.Querier, ws, group uuid.UUID, memberType string, users []uuid.UUID) ([]uuid.UUID, error) {
	ids, err := collect(ctx, q, sqlAddMembers, ws, group, memberType, users)
	return ids, mapWrite(err, ErrMemberTypeMismatch)
}

func (PgStore) RemoveMember(ctx context.Context, q db.Querier, ws, group, user uuid.UUID) (bool, error) {
	tag, err := q.Exec(ctx, sqlRemoveMember, ws, group, user)
	return err == nil && tag.RowsAffected() == 1, err
}

// collect runs a statement that returns one uuid per row and answers them in id order.
func collect(ctx context.Context, q db.Querier, sql string, args ...any) ([]uuid.UUID, error) {
	rows, err := q.Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	out, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
	if err != nil {
		return nil, err
	}
	slices.SortFunc(out, func(a, b uuid.UUID) int { return slices.Compare(a[:], b[:]) })
	return out, nil
}
