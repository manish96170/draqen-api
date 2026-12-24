package fieldcfg

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/manish96170/draqen-api/internal/platform/config"
	"github.com/manish96170/draqen-api/internal/platform/db"
)

// Kinds of Store.Exist.
const (
	ExistTeams    = "teams"
	ExistTypes    = "types"
	ExistStatuses = "statuses"
	ExistRoles    = "roles"
	ExistGroups   = "groups"
)

const (
	sqlExTeams    = `-- name: FcExTeams :many` + "\n" + `SELECT id FROM teams WHERE workspace_id = $1 AND id = ANY($2::uuid[]) AND deleted_at IS NULL AND archived_at IS NULL`
	sqlExTypes    = `-- name: FcExTypes :many` + "\n" + `SELECT id FROM issue_types WHERE workspace_id = $1 AND id = ANY($2::uuid[]) AND archived_at IS NULL`
	sqlExStatuses = `-- name: FcExStatuses :many` + "\n" + `SELECT id FROM statuses WHERE workspace_id = $1 AND id = ANY($2::uuid[]) AND deleted_at IS NULL`
	sqlExRoles    = `-- name: FcExRoles :many` + "\n" + `SELECT id FROM roles WHERE workspace_id = $1 AND id = ANY($2::uuid[]) AND deleted_at IS NULL`
	sqlExGroups   = `-- name: FcExGroups :many` + "\n" + `SELECT id FROM groups WHERE workspace_id = $1 AND id = ANY($2::uuid[]) AND archived_at IS NULL`

	sqlMxDraft = `-- name: FcMxDraft :one
SELECT id, version, status, document FROM config_drafts WHERE workspace_id = $1 AND domain = 'fields' AND subject_id IS NULL
  AND status IN ('open', 'conflicted') ORDER BY created_at DESC, id DESC LIMIT 1`
	sqlMxDraftLock = sqlMxDraft + ` FOR UPDATE`
	sqlMxVersions  = `-- name: FcMxVersions :many
SELECT version, source, comment, published_by_id, to_char(published_at AT TIME ZONE 'UTC', 'YYYY-MM-DD"T"HH24:MI:SS"Z"') FROM config_versions
WHERE workspace_id = $1 AND domain = 'fields' AND subject_id IS NULL AND ($2 = 0 OR version < $2) ORDER BY version DESC LIMIT $3`
	sqlMxVersion = `-- name: FcMxVersion :one
SELECT version, source, comment, published_by_id, to_char(published_at AT TIME ZONE 'UTC', 'YYYY-MM-DD"T"HH24:MI:SS"Z"'), snapshot FROM config_versions
WHERE workspace_id = $1 AND domain = 'fields' AND subject_id IS NULL AND version = $2`
	sqlMxLockEpoch = `-- name: FcMxLockEpoch :one` + "\n" + `SELECT fields_epoch FROM config_epochs WHERE workspace_id = $1 FOR UPDATE`
)

func (PgStore) Exist(ctx context.Context, q db.Querier, ws uuid.UUID, kind string, ids []uuid.UUID) (map[uuid.UUID]bool, error) {
	out := map[uuid.UUID]bool{}
	if len(ids) == 0 {
		return out, nil
	}
	var rows pgx.Rows
	var err error
	switch kind {
	case ExistTeams:
		rows, err = q.Query(ctx, sqlExTeams, ws, ids)
	case ExistTypes:
		rows, err = q.Query(ctx, sqlExTypes, ws, ids)
	case ExistStatuses:
		rows, err = q.Query(ctx, sqlExStatuses, ws, ids)
	case ExistRoles:
		rows, err = q.Query(ctx, sqlExRoles, ws, ids)
	case ExistGroups:
		rows, err = q.Query(ctx, sqlExGroups, ws, ids)
	default:
		return nil, fmt.Errorf("fieldcfg: unknown fact kind %q", kind)
	}
	if err != nil {
		return nil, fmt.Errorf("fieldcfg: read %s: %w", kind, err)
	}
	defer rows.Close()
	for rows.Next() {
		var id uuid.UUID
		if err = rows.Scan(&id); err != nil {
			return nil, err
		}
		out[id] = true
	}
	return out, rows.Err()
}

func (PgStore) DraftOf(ctx context.Context, q db.Querier, ws uuid.UUID) (DraftInfo, bool, error) {
	var d DraftInfo
	err := q.QueryRow(ctx, sqlMxDraft, ws).Scan(&d.ID, &d.Version, &d.Status, &d.Doc)
	if errors.Is(err, pgx.ErrNoRows) {
		return DraftInfo{}, false, nil
	}
	return d, err == nil, err
}

// LockDraft takes the epoch row (lock-order step 1) and then the open draft FOR UPDATE, so an expected_draft_version check cannot race a save.
func (PgStore) LockDraft(ctx context.Context, tx db.Tx, ws uuid.UUID) (DraftInfo, bool, error) {
	if err := config.Init(ctx, tx, ws); err != nil {
		return DraftInfo{}, false, err
	}
	var e int64
	if err := tx.QueryRow(ctx, sqlMxLockEpoch, ws).Scan(&e); err != nil {
		return DraftInfo{}, false, fmt.Errorf("fieldcfg: lock epochs: %w", err)
	}
	var d DraftInfo
	err := tx.QueryRow(ctx, sqlMxDraftLock, ws).Scan(&d.ID, &d.Version, &d.Status, &d.Doc)
	if errors.Is(err, pgx.ErrNoRows) {
		return DraftInfo{}, false, nil
	}
	return d, err == nil, err
}

func (PgStore) Versions(ctx context.Context, q db.Querier, ws uuid.UUID, first, before int) ([]VersionRow, error) {
	rows, err := q.Query(ctx, sqlMxVersions, ws, before, first)
	if err != nil {
		return nil, fmt.Errorf("fieldcfg: list versions: %w", err)
	}
	defer rows.Close()
	var out []VersionRow
	for rows.Next() {
		var v VersionRow
		if err = rows.Scan(&v.Number, &v.Source, &v.Comment, &v.PublishedBy, &v.PublishedAt); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

func (PgStore) Version(ctx context.Context, q db.Querier, ws uuid.UUID, number int) (VersionRow, bool, error) {
	var v VersionRow
	err := q.QueryRow(ctx, sqlMxVersion, ws, number).Scan(&v.Number, &v.Source, &v.Comment, &v.PublishedBy, &v.PublishedAt, &v.Snapshot)
	if errors.Is(err, pgx.ErrNoRows) {
		return VersionRow{}, false, nil
	}
	return v, err == nil, err
}

const sqlMxEpoch = `-- name: FcMxEpoch :one` + "\n" + `SELECT fields_epoch FROM config_epochs WHERE workspace_id = $1`

// Epoch is config_epochs.fields_epoch; a workspace without a row has epoch 1 (the default of the column).
func (PgStore) Epoch(ctx context.Context, q db.Querier, ws uuid.UUID) (int64, error) {
	var e int64
	err := q.QueryRow(ctx, sqlMxEpoch, ws).Scan(&e)
	if errors.Is(err, pgx.ErrNoRows) {
		return 1, nil
	}
	return e, err
}
