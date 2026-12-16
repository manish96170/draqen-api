package publish

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/workflow/draft"
)

// Locks first (lock-order step 2: workflow and status rows), so a status deletion job cannot commit between the snapshot and the writes.
const (
	sqlLockWorkflow = `-- name: PubLockWorkflow :one
SELECT 1 FROM workflows WHERE workspace_id = $1 AND id = $2 FOR NO KEY UPDATE`
	sqlLockStatuses = `-- name: PubLockStatuses :many
SELECT id FROM statuses WHERE workspace_id = $1 AND workflow_id = $2 ORDER BY id FOR NO KEY UPDATE`
	sqlSetWorkflow = `-- name: PubSetWorkflow :one
UPDATE workflows SET name_i18n = coalesce($3::jsonb, name_i18n), name_default = coalesce($4, name_default),
  description_i18n = CASE WHEN $5 THEN $6::jsonb ELSE description_i18n END, version = version + 1, published_version = $7
WHERE workspace_id = $1 AND id = $2 RETURNING published_version`
	sqlLastVersion = `-- name: PubLastVersion :one
SELECT coalesce(max(version), 0) FROM config_versions WHERE workspace_id = $1 AND domain = 'workflow' AND subject_id = $2`
)

// Write applies the plan inside the publish transaction and returns the new published_version of the workflow row.
func (PgStore) Write(ctx context.Context, tx db.Tx, ws uuid.UUID, p Plan) (int, error) {
	pv, err := bump(ctx, tx, ws, p)
	if err != nil {
		return 0, err
	}
	if err := writeStatuses(ctx, tx, ws, p); err != nil {
		return 0, err
	}
	if err := writeTransitions(ctx, tx, ws, p); err != nil {
		return 0, err
	}
	if err := writeGates(ctx, tx, ws, p); err != nil {
		return 0, err
	}
	return pv, refreshReferences(ctx, tx, ws, p)
}

// Lock takes the workflow row and every status row of it FOR NO KEY UPDATE, in id order.
func (PgStore) Lock(ctx context.Context, tx db.Tx, ws, wf uuid.UUID) error {
	var one int
	if err := tx.QueryRow(ctx, sqlLockWorkflow, ws, wf).Scan(&one); err != nil {
		return fmt.Errorf("publish: lock workflow: %w", err)
	}
	rows, err := tx.Query(ctx, sqlLockStatuses, ws, wf)
	if err != nil {
		return fmt.Errorf("publish: lock statuses: %w", err)
	}
	_, err = collectIDs(rows)
	return err
}

func bump(ctx context.Context, tx db.Tx, ws uuid.UUID, p Plan) (int, error) {
	var name, name2, descr any
	if p.MetaChanged {
		raw, err := json.Marshal(p.Meta.NameI18n)
		if err != nil {
			return 0, err
		}
		name, name2 = raw, draft.NameDefault(p.Meta.NameI18n)
		descr = jsonOrNil(p.Meta.DescriptionI18n)
	}
	var last, pv int
	if err := tx.QueryRow(ctx, sqlLastVersion, ws, p.Workflow).Scan(&last); err != nil {
		return 0, fmt.Errorf("publish: read last version: %w", err)
	}
	if err := tx.QueryRow(ctx, sqlSetWorkflow, ws, p.Workflow, name, name2, p.MetaChanged, descr, last).Scan(&pv); err != nil {
		return 0, fmt.Errorf("publish: bump workflow: %w", err)
	}
	return pv, nil
}
