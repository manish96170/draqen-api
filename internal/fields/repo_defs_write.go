package fields

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

func (PgStore) Insert(ctx context.Context, q db.Querier, ws, by uuid.UUID, d Def) (bool, error) {
	name, _ := json.Marshal(d.NameI18n)
	var desc any
	if len(d.DescriptionI18n) > 0 {
		desc, _ = json.Marshal(d.DescriptionI18n)
	}
	var id uuid.UUID
	err := q.QueryRow(ctx, sqlInsert, d.ID, ws, d.Key, d.Type, d.EntityType, name, desc, d.IsRoleField, []byte(d.TypeConfig), d.SortKey, nilUUID(by), d.CreatedAt).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	var pg *pgconn.PgError
	if errors.As(err, &pg) && pg.Code == "23514" {
		return false, invalid("key", "too_many_items", "A workspace has at most 200 active custom fields.")
	}
	return err == nil, err
}

func (PgStore) Update(ctx context.Context, q db.Querier, ws uuid.UUID, d Def) error {
	name, _ := json.Marshal(d.NameI18n)
	var desc any
	if len(d.DescriptionI18n) > 0 {
		desc, _ = json.Marshal(d.DescriptionI18n)
	}
	_, err := q.Exec(ctx, sqlUpdate, ws, d.ID, name, desc, []byte(d.TypeConfig), d.IsIndexed, d.SortKey, d.Version, d.UpdatedAt)
	return err
}

func (PgStore) SetArchived(ctx context.Context, q db.Querier, ws, id uuid.UUID, archived bool) error {
	_, err := q.Exec(ctx, sqlArchive, ws, id, archived)
	return err
}

func (PgStore) LockingJob(ctx context.Context, q db.Querier, ws, id uuid.UUID) (*uuid.UUID, error) {
	var j uuid.UUID
	err := q.QueryRow(ctx, sqlLocking, ws, id).Scan(&j)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	return &j, err
}

func nilUUID(u uuid.UUID) any {
	if u == uuid.Nil {
		return nil
	}
	return u
}
