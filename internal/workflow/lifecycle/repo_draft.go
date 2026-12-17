package lifecycle

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

const (
	sqlDraft = `-- name: LcDraft :one
SELECT id, version, base_version, status, document, validation, updated_by_id, updated_at
FROM config_drafts WHERE workspace_id = $1 AND domain = 'workflow' AND subject_id = $2 AND status IN ('open', 'publishing', 'conflicted')
ORDER BY created_at DESC, id DESC LIMIT 1`
	sqlGateTypes = `-- name: LcGateTypes :many
SELECT key, schema_version, params_schema, requires_entitlement, applicable_on FROM gate_types ORDER BY key`
)

func jsonMap(raw []byte) (map[string]string, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	var m map[string]string
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil, fmt.Errorf("lifecycle: stored i18n map: %w", err)
	}
	return m, nil
}

func (PgStore) Draft(ctx context.Context, q db.Querier, ws, wf uuid.UUID) (Draft, bool, error) {
	var d Draft
	err := q.QueryRow(ctx, sqlDraft, ws, wf).Scan(&d.ID, &d.Version, &d.BaseVersion, &d.Status, &d.Document, &d.Validation, &d.UpdatedByID, &d.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return Draft{}, false, nil
	}
	if err != nil {
		return Draft{}, false, fmt.Errorf("lifecycle: read draft: %w", err)
	}
	return d, true, nil
}

func (PgStore) GateTypes(ctx context.Context, q db.Querier) ([]GateType, error) {
	rows, err := q.Query(ctx, sqlGateTypes)
	if err != nil {
		return nil, fmt.Errorf("lifecycle: list gate types: %w", err)
	}
	defer rows.Close()
	var out []GateType
	for rows.Next() {
		var g GateType
		if err = rows.Scan(&g.Key, &g.SchemaVersion, &g.ParamsSchema, &g.RequiresEntitlement, &g.ApplicableOn); err != nil {
			return nil, fmt.Errorf("lifecycle: scan gate type: %w", err)
		}
		out = append(out, g)
	}
	return out, rows.Err()
}
