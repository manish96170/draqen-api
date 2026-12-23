package fieldcfg

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/ids"
)

const (
	sqlFieldsEpoch = `-- name: FcEpoch :one
SELECT fields_epoch FROM config_epochs WHERE workspace_id = $1`
	sqlCacheGet = `-- name: FcCacheGet :one
SELECT fields, source_map, fields_epoch, etag FROM effective_field_configs
WHERE workspace_id = $1 AND team_id = $2 AND issue_type_id IS NOT DISTINCT FROM $3::uuid`
	sqlCacheLock = `-- name: FcCacheLock :exec
SELECT pg_advisory_xact_lock(hashtextextended($1::text, 0))`
	sqlCachePut = `-- name: FcCachePut :exec
INSERT INTO effective_field_configs (id, workspace_id, team_id, issue_type_id, fields, source_map, fields_epoch, etag)
VALUES ($1, $2, $3, $4::uuid, $5, $6, $7, $8)
ON CONFLICT ON CONSTRAINT uq_effective_field_configs_context DO UPDATE
SET fields = EXCLUDED.fields, source_map = EXCLUDED.source_map, fields_epoch = EXCLUDED.fields_epoch, etag = EXCLUDED.etag, computed_at = now()
WHERE effective_field_configs.fields_epoch <= EXCLUDED.fields_epoch`
)

// PgCacheStore is the CacheStore over effective_field_configs and config_epochs. A workspace without an epoch row is at epoch 1 (the column default).
type PgCacheStore struct{}

var _ CacheStore = PgCacheStore{}

func (PgCacheStore) Epoch(ctx context.Context, q db.Querier, ws uuid.UUID) (int64, error) {
	var e int64
	err := q.QueryRow(ctx, sqlFieldsEpoch, ws).Scan(&e)
	if errors.Is(err, pgx.ErrNoRows) {
		return 1, nil
	}
	if err != nil {
		return 0, fmt.Errorf("fieldcfg: read fields epoch: %w", err)
	}
	return e, nil
}

func (PgCacheStore) Get(ctx context.Context, q db.Querier, ws, team uuid.UUID, issueType *uuid.UUID) (*CacheRow, error) {
	var fields, sources []byte
	var r CacheRow
	err := q.QueryRow(ctx, sqlCacheGet, ws, team, issueType).Scan(&fields, &sources, &r.Epoch, &r.ETag)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("fieldcfg: read effective row: %w", err)
	}
	var doc struct {
		Items []Resolved  `json:"items"`
		Defs  []CustomDef `json:"defs"`
	}
	if err = json.Unmarshal(fields, &doc); err != nil {
		return nil, fmt.Errorf("fieldcfg: decode effective row: %w", err)
	}
	if err = json.Unmarshal(sources, &r.Sources); err != nil {
		return nil, fmt.Errorf("fieldcfg: decode source map: %w", err)
	}
	r.Items, r.Defs = doc.Items, doc.Defs
	return &r, nil
}

func (PgCacheStore) Lock(ctx context.Context, tx db.Tx, ws, team uuid.UUID, issueType *uuid.UUID) error {
	if _, err := tx.Exec(ctx, sqlCacheLock, "fields.effective:"+ws.String()+":"+team.String()+":"+typeKey(issueType)); err != nil {
		return fmt.Errorf("fieldcfg: lock effective row: %w", err)
	}
	return nil
}

func (PgCacheStore) Put(ctx context.Context, q db.Querier, ws, team uuid.UUID, issueType *uuid.UUID, row CacheRow) error {
	fields, err := EncodeFields(row.Items, row.Defs)
	if err != nil {
		return err
	}
	src, err := json.Marshal(row.Sources)
	if err != nil {
		return err
	}
	if _, err = q.Exec(ctx, sqlCachePut, ids.New(), ws, team, issueType, fields, src, row.Epoch, row.ETag); err != nil {
		return fmt.Errorf("fieldcfg: store effective row: %w", err)
	}
	return nil
}
