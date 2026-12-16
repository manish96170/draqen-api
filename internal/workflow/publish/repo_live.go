package publish

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/workflow/draft"
)

const (
	sqlWorkflow = `-- name: PubWorkflow :one
SELECT name_i18n, description_i18n, coalesce(seed_key, ''), archived_at IS NOT NULL FROM workflows WHERE workspace_id = $1 AND id = $2`
	sqlStatuses = `-- name: PubStatuses :many
SELECT id, name_i18n, description_i18n, category, color, customer_label, coalesce(system_key, ''), is_default, sort_key
FROM statuses WHERE workspace_id = $1 AND workflow_id = $2 AND deleted_at IS NULL ORDER BY sort_key, id`
)

// PgStore is the Store over the workflow, config and identity tables. RLS isolates the workspace; every statement also names it (the belt of F06 6).
type PgStore struct{}

var _ Store = PgStore{}

// Live reads the live workflow as a draft document (the Snapshot of the plug-in); the SLA pause list is filled by the caller.
func (PgStore) Live(ctx context.Context, q db.Querier, ws, wf uuid.UUID) (draft.Doc, LiveInfo, error) {
	doc := draft.Doc{V: draft.Version}
	var name, descr []byte
	var archived bool
	err := q.QueryRow(ctx, sqlWorkflow, ws, wf).Scan(&name, &descr, &doc.Workflow.SeedKey, &archived)
	if errors.Is(err, pgx.ErrNoRows) {
		return draft.Doc{}, LiveInfo{}, nil
	}
	if err != nil {
		return draft.Doc{}, LiveInfo{}, fmt.Errorf("publish: load workflow: %w", err)
	}
	if err := unmarshalMap(name, &doc.Workflow.NameI18n); err != nil {
		return draft.Doc{}, LiveInfo{}, err
	}
	if err := unmarshalMap(descr, &doc.Workflow.DescriptionI18n); err != nil {
		return draft.Doc{}, LiveInfo{}, err
	}
	if doc.Statuses, err = loadStatuses(ctx, q, ws, wf); err != nil {
		return draft.Doc{}, LiveInfo{}, err
	}
	if doc.Transitions, err = loadTransitions(ctx, q, ws, wf); err != nil {
		return draft.Doc{}, LiveInfo{}, err
	}
	return doc, LiveInfo{Found: true, Archived: archived}, nil
}

func unmarshalMap(raw []byte, out *map[string]string) error {
	if len(raw) == 0 {
		return nil
	}
	if err := json.Unmarshal(raw, out); err != nil {
		return fmt.Errorf("%w: %w", ErrSnapshotDoc, err)
	}
	return nil
}

func loadStatuses(ctx context.Context, q db.Querier, ws, wf uuid.UUID) ([]draft.Status, error) {
	rows, err := q.Query(ctx, sqlStatuses, ws, wf)
	if err != nil {
		return nil, fmt.Errorf("publish: load statuses: %w", err)
	}
	defer rows.Close()
	out := []draft.Status{}
	for rows.Next() {
		var s draft.Status
		var name, descr, label []byte
		if err := rows.Scan(&s.ID, &name, &descr, &s.Category, &s.Color, &label, &s.SystemKey, &s.IsDefault, &s.SortKey); err != nil {
			return nil, fmt.Errorf("publish: scan status: %w", err)
		}
		for _, f := range []struct {
			raw []byte
			dst *map[string]string
		}{{name, &s.NameI18n}, {descr, &s.DescriptionI18n}, {label, &s.CustomerLabel}} {
			if err := unmarshalMap(f.raw, f.dst); err != nil {
				return nil, err
			}
		}
		out = append(out, s)
	}
	return out, rows.Err()
}
