package teams

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

const (
	pgUnique = "23505"
	pgCheck  = "23514"
)

// mapWrite turns the constraint and trigger violations of a teams write into the service errors. The same ErrKeyTaken answers a team key, an alias, a
// reserved row and a row the caller cannot see: nothing tells them apart.
func mapWrite(err error) error {
	var pe *pgconn.PgError
	if !errors.As(err, &pe) {
		return err
	}
	switch pe.Code {
	case pgUnique:
		return ErrKeyTaken
	case pgCheck:
		return ErrInvalidTree
	}
	return err
}

func (PgStore) Insert(ctx context.Context, q db.Querier, t Team) error {
	_, err := q.Exec(ctx, sqlInsert, t.ID, t.WorkspaceID, t.Key, t.Name, t.Description, t.Icon, t.Color, t.SortKey, t.IsPrivate, t.ParentTeamID, t.OrganizationID, t.CreatedByID)
	return mapWrite(err)
}

func (PgStore) InsertClosure(ctx context.Context, q db.Querier, ws, id uuid.UUID, parent *uuid.UUID) error {
	if _, err := q.Exec(ctx, sqlClosureSelf, ws, id); err != nil {
		return err
	}
	if parent == nil {
		return nil
	}
	_, err := q.Exec(ctx, sqlClosureParent, ws, id, *parent)
	return mapWrite(err)
}

func (PgStore) Update(ctx context.Context, q db.Querier, ws, id uuid.UUID, version int, f Fields, key *string) (bool, error) {
	var tag pgconn.CommandTag
	var err error
	if key == nil {
		tag, err = q.Exec(ctx, sqlUpdate, ws, id, version, f.Name, f.Description, f.Icon, f.Color)
	} else {
		tag, err = q.Exec(ctx, sqlUpdateKey, ws, id, version, f.Name, f.Description, f.Icon, f.Color, *key)
	}
	if err != nil {
		return false, mapWrite(err)
	}
	return tag.RowsAffected() == 1, nil
}

func (PgStore) SetKeyLocked(ctx context.Context, q db.Querier, ws, id uuid.UUID) (live, set bool, err error) {
	tag, err := q.Exec(ctx, sqlSetLocked, ws, id)
	if err != nil {
		return false, false, err
	}
	if tag.RowsAffected() == 1 {
		return true, true, nil
	}
	live, _, err = PgStore{}.KeyLocked(ctx, q, ws, id)
	return live, false, err
}
