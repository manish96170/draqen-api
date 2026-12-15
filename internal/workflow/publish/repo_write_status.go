package publish

import (
	"context"
	"encoding/json"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/workflow/draft"
)

const (
	// Parking frees the unique name and system key of a status that changes either, so two statuses can swap them in one publish.
	sqlParkStatus = `-- name: PubParkStatus :exec
UPDATE statuses SET name_default = id::text, system_key = NULL WHERE workspace_id = $1 AND id = $2 AND deleted_at IS NULL`
	sqlInsertStatus = `-- name: PubInsertStatus :exec
INSERT INTO statuses (id, workspace_id, workflow_id, name_i18n, name_default, description_i18n, category, color, customer_label, system_key, is_default, sort_key)
VALUES ($2, $1, $3, $4::jsonb, $5, $6::jsonb, $7, $8, $9::jsonb, $10, $11, $12)`
	sqlUpdateStatus = `-- name: PubUpdateStatus :exec
UPDATE statuses SET name_i18n = $4::jsonb, name_default = $5, description_i18n = $6::jsonb, category = $7, color = $8, customer_label = $9::jsonb,
  system_key = $10, is_default = $11, sort_key = $12, version = version + 1 WHERE workspace_id = $1 AND workflow_id = $3 AND id = $2 AND deleted_at IS NULL`
	sqlReviveStatus = `-- name: PubReviveStatus :exec
UPDATE statuses SET name_i18n = $4::jsonb, name_default = $5, description_i18n = $6::jsonb, category = $7, color = $8, customer_label = $9::jsonb,
  system_key = $10, is_default = $11, sort_key = $12, version = version + 1, deleted_at = NULL WHERE workspace_id = $1 AND workflow_id = $3 AND id = $2 AND deleted_at IS NOT NULL`
)

func statusArgs(ws, wf uuid.UUID, s draft.Status) []any {
	name, _ := json.Marshal(s.NameI18n)
	return []any{ws, s.ID, wf, name, draft.NameDefault(s.NameI18n), jsonOrNil(s.DescriptionI18n), s.Category, s.Color, jsonOrNil(s.CustomerLabel),
		textOrNil(s.SystemKey), s.IsDefault, s.SortKey}
}

func writeStatuses(ctx context.Context, tx db.Tx, ws uuid.UUID, p Plan) error {
	bt := &batch{}
	for _, c := range p.StatusUpdated {
		if c.Row && (c.Old.SystemKey != c.New.SystemKey || !eqMap(c.Old.NameI18n, c.New.NameI18n)) {
			bt.add(sqlParkStatus, true, []any{ws, c.New.ID})
		}
	}
	for _, s := range p.StatusRevived {
		bt.add(sqlReviveStatus, true, statusArgs(ws, p.Workflow, s))
	}
	for _, s := range p.StatusAdded {
		bt.add(sqlInsertStatus, true, statusArgs(ws, p.Workflow, s))
	}
	for _, c := range p.StatusUpdated {
		if c.Row {
			bt.add(sqlUpdateStatus, true, statusArgs(ws, p.Workflow, c.New))
		}
	}
	return run(ctx, tx, bt)
}
