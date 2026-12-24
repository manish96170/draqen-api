package fields

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/manish96170/draqen-api/internal/fieldcfg"
	"github.com/manish96170/draqen-api/internal/platform/db"
)

const (
	defCols = `id, key, type, entity_type, name_i18n, description_i18n, is_role_field, type_config, is_indexed, index_suggested_at, schema_version,
  archived_at IS NOT NULL, sort_key, version, created_at, updated_at`
	sqlGet = `-- name: FdGet :one
SELECT ` + defCols + ` FROM custom_field_defs WHERE workspace_id = $1 AND id = $2`
	sqlGetLock = `-- name: FdGetLock :one
SELECT ` + defCols + ` FROM custom_field_defs WHERE workspace_id = $1 AND id = $2 FOR UPDATE`
	sqlList = `-- name: FdList :many
SELECT ` + defCols + ` FROM custom_field_defs
WHERE workspace_id = $1 AND entity_type = $2 AND ($3::bool OR archived_at IS NULL)
  AND ($4 = '' OR ($4 = 'role') = is_role_field)
  AND ($5 = '' OR (sort_key, id) > ($5::text COLLATE "C", $6::uuid))
ORDER BY sort_key, id LIMIT $7`
	sqlCount = `-- name: FdCount :one
SELECT count(*) FROM custom_field_defs WHERE workspace_id = $1 AND archived_at IS NULL`
	sqlLastSort = `-- name: FdLastSort :one
SELECT coalesce(max(sort_key COLLATE "C"), '') FROM custom_field_defs WHERE workspace_id = $1`
	sqlInsert = `-- name: FdInsert :one
INSERT INTO custom_field_defs (id, workspace_id, key, type, entity_type, name_i18n, description_i18n, is_role_field, type_config, schema_version, sort_key,
  version, created_by_type, created_by_id, created_at, updated_at)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, 1, $10, 1, 'user', $11, $12, $12)
ON CONFLICT (workspace_id, key) DO NOTHING RETURNING id`
	sqlUpdate = `-- name: FdUpdate :exec
UPDATE custom_field_defs SET name_i18n = $3, description_i18n = $4, type_config = $5, is_indexed = $6, sort_key = $7, version = $8, updated_at = $9
WHERE workspace_id = $1 AND id = $2`
	sqlArchive = `-- name: FdArchive :exec
UPDATE custom_field_defs SET archived_at = CASE WHEN $3::bool THEN now() ELSE NULL END WHERE workspace_id = $1 AND id = $2`
	sqlLocking = `-- name: FdLocking :one
SELECT id FROM field_change_jobs WHERE workspace_id = $1 AND field_id = $2 AND status IN ('queued', 'running') LIMIT 1`
)

// PgStore is the Store over the config tables. The workspace id is bound in every statement; row level security is the second fence.
type PgStore struct{}

var _ Store = PgStore{}

func scanDef(row pgx.Row) (Def, error) {
	var d Def
	var id uuid.UUID
	var name, desc, tc []byte
	err := row.Scan(&id, &d.Key, &d.Type, &d.EntityType, &name, &desc, &d.IsRoleField, &tc, &d.IsIndexed, &d.IndexSuggestedAt, &d.SchemaVersion,
		&d.Archived, &d.SortKey, &d.Version, &d.CreatedAt, &d.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return Def{}, ErrNotFound
	}
	if err != nil {
		return Def{}, fmt.Errorf("fields: read definition: %w", err)
	}
	d.ID, d.Field, d.Kind, d.TypeConfig = &id, fieldcfg.CustomRef(d.Key), KindCustom, tc
	if d.IsRoleField {
		d.Kind = KindRole
	}
	if err = json.Unmarshal(name, &d.NameI18n); err != nil {
		return Def{}, fmt.Errorf("fields: stored name: %w", err)
	}
	if len(desc) > 0 {
		_ = json.Unmarshal(desc, &d.DescriptionI18n)
	}
	return d, nil
}

func (PgStore) Get(ctx context.Context, q db.Querier, ws, id uuid.UUID, lock bool) (Def, error) {
	if lock {
		return scanDef(q.QueryRow(ctx, sqlGetLock, ws, id))
	}
	return scanDef(q.QueryRow(ctx, sqlGet, ws, id))
}

func (PgStore) List(ctx context.Context, q db.Querier, ws uuid.UUID, in ListQuery, afterSort string, afterID uuid.UUID, limit int) ([]Def, error) {
	kind := ""
	switch in.Kind {
	case KindRole, KindCustom:
		kind = in.Kind
	}
	rows, err := q.Query(ctx, sqlList, ws, in.EntityType, in.IncludeArchived, kind, afterSort, afterID, limit)
	if err != nil {
		return nil, fmt.Errorf("fields: list definitions: %w", err)
	}
	defer rows.Close()
	var out []Def
	for rows.Next() {
		d, err := scanDef(rows)
		if err != nil {
			return nil, err
		}
		if in.Kind == KindCustom && d.IsRoleField {
			continue
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

func (PgStore) CountLive(ctx context.Context, q db.Querier, ws uuid.UUID) (int, error) {
	var n int
	err := q.QueryRow(ctx, sqlCount, ws).Scan(&n)
	return n, err
}

func (PgStore) LastSortKey(ctx context.Context, q db.Querier, ws uuid.UUID) (string, error) {
	var s string
	err := q.QueryRow(ctx, sqlLastSort, ws).Scan(&s)
	return s, err
}
