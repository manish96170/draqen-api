package publish

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/manish96170/draqen-api/internal/platform/config"
	"github.com/manish96170/draqen-api/internal/platform/db"
)

const (
	verCols = `id, version, source, comment, diff, restored_from_version, published_by_id, published_at`
	// Keyset on the version number, newest first: one extra row says whether another page exists.
	sqlVersions = `-- name: PubVersions :many
SELECT ` + verCols + ` FROM config_versions WHERE workspace_id = $1 AND domain = 'workflow' AND subject_id = $2 AND ($3 = 0 OR version < $3)
ORDER BY version DESC LIMIT $4`
	sqlVersion = `-- name: PubVersion :one
SELECT ` + verCols + `, snapshot FROM config_versions WHERE workspace_id = $1 AND domain = 'workflow' AND subject_id = $2 AND version = $3`
	sqlExists = `-- name: PubExists :one
SELECT 1 FROM workflows WHERE workspace_id = $1 AND id = $2`
	sqlLatestDraft = `-- name: PubLatestDraft :one
SELECT d.id, d.version, d.status, coalesce(d.published_version_id, '00000000-0000-0000-0000-000000000000'::uuid), coalesce(v.version, 0)
FROM config_drafts d LEFT JOIN config_versions v ON v.workspace_id = d.workspace_id AND v.id = d.published_version_id
WHERE d.workspace_id = $1 AND d.domain = 'workflow' AND d.subject_id = $2 ORDER BY d.created_at DESC, d.id DESC LIMIT 1`
	sqlLockEpochRow = `-- name: PubLockEpochs :one
SELECT workflow_epoch FROM config_epochs WHERE workspace_id = $1 FOR UPDATE`
	sqlLockDraft = `-- name: PubLockDraft :one
SELECT d.id, d.version, d.status, coalesce(d.published_version_id, '00000000-0000-0000-0000-000000000000'::uuid),
  coalesce((SELECT v.version FROM config_versions v WHERE v.workspace_id = d.workspace_id AND v.id = d.published_version_id), 0)
FROM config_drafts d WHERE d.workspace_id = $1 AND d.domain = 'workflow' AND d.subject_id = $2 ORDER BY d.created_at DESC, d.id DESC LIMIT 1 FOR UPDATE`
)

// Versions returns up to first versions older than before (0 = newest), newest first.
func (PgStore) Versions(ctx context.Context, q db.Querier, ws, wf uuid.UUID, first, before int) (VersionPage, error) {
	rows, err := q.Query(ctx, sqlVersions, ws, wf, before, first+1)
	if err != nil {
		return VersionPage{}, fmt.Errorf("publish: list versions: %w", err)
	}
	defer rows.Close()
	var page VersionPage
	for rows.Next() {
		v, err := scanVersion(rows.Scan)
		if err != nil {
			return VersionPage{}, err
		}
		page.Nodes = append(page.Nodes, v)
	}
	if err := rows.Err(); err != nil {
		return VersionPage{}, err
	}
	if len(page.Nodes) > first {
		page.Nodes, page.HasNext = page.Nodes[:first], true
	}
	return page, nil
}

func scanVersion(scan func(...any) error, extra ...any) (VersionRow, error) {
	var v VersionRow
	var diff []byte
	if err := scan(append([]any{&v.ID, &v.Number, &v.Source, &v.Comment, &diff, &v.RestoredFrom, &v.PublishedBy, &v.PublishedAt}, extra...)...); err != nil {
		return v, fmt.Errorf("publish: scan version: %w", err)
	}
	v.DiffSummary = summaryOf(diff)
	return v, nil
}

func summaryOf(diff []byte) map[string]int {
	var ops []struct {
		Op string `json:"op"`
	}
	out := map[string]int{"added": 0, "changed": 0, "removed": 0}
	if json.Unmarshal(diff, &ops) != nil {
		return out
	}
	for _, o := range ops {
		switch o.Op {
		case "add":
			out["added"]++
		case "replace":
			out["changed"]++
		case "remove":
			out["removed"]++
		}
	}
	return out
}

func (PgStore) Version(ctx context.Context, q db.Querier, ws, wf uuid.UUID, number int) (VersionRow, bool, error) {
	var snap []byte
	row := q.QueryRow(ctx, sqlVersion, ws, wf, number)
	v, err := scanVersion(row.Scan, &snap)
	if errors.Is(err, pgx.ErrNoRows) || errors.Is(errors.Unwrap(err), pgx.ErrNoRows) {
		return VersionRow{}, false, nil
	}
	v.Snapshot = snap
	return v, err == nil, err
}

// LatestDraft is the newest draft row of the workflow whatever its status (open, conflicted, published); Found false when it never had one.
func (PgStore) LatestDraft(ctx context.Context, q db.Querier, ws, wf uuid.UUID) (DraftRef, bool, error) {
	var d DraftRef
	err := q.QueryRow(ctx, sqlLatestDraft, ws, wf).Scan(&d.ID, &d.Version, &d.Status, &d.VersionID, &d.Number)
	if errors.Is(err, pgx.ErrNoRows) {
		return DraftRef{}, false, nil
	}
	return d, err == nil, err
}

func (PgStore) Exists(ctx context.Context, q db.Querier, ws, wf uuid.UUID) (bool, error) {
	var one int
	err := q.QueryRow(ctx, sqlExists, ws, wf).Scan(&one)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	return err == nil, err
}

func (PgStore) LockLatestDraft(ctx context.Context, tx db.Tx, ws, wf uuid.UUID) (DraftRef, bool, error) {
	if err := config.Init(ctx, tx, ws); err != nil {
		return DraftRef{}, false, err
	}
	var epoch int64
	if err := tx.QueryRow(ctx, sqlLockEpochRow, ws).Scan(&epoch); err != nil {
		return DraftRef{}, false, fmt.Errorf("publish: lock epochs: %w", err)
	}
	var d DraftRef
	err := tx.QueryRow(ctx, sqlLockDraft, ws, wf).Scan(&d.ID, &d.Version, &d.Status, &d.VersionID, &d.Number)
	if errors.Is(err, pgx.ErrNoRows) {
		return DraftRef{}, false, nil
	}
	return d, err == nil, err
}
