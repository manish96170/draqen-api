package publish

import (
	"context"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/workflow/draft"
)

const (
	sqlDeleteGate = `-- name: PubDeleteGate :exec
DELETE FROM workflow_gates WHERE workspace_id = $1 AND workflow_id = $2 AND id = $3`
	sqlInsertGate = `-- name: PubInsertGate :exec
INSERT INTO workflow_gates (id, workspace_id, workflow_id, transition_id, gate_type, config, config_schema_version, when_filter, message_i18n, position, is_enabled)
VALUES ($1, $2, $3, $4, $5, $6::jsonb, $7, $8::jsonb, $9::jsonb, $10, $11)`
	sqlUpdateGate = `-- name: PubUpdateGate :exec
UPDATE workflow_gates SET gate_type = $5, config = $6::jsonb, config_schema_version = $7, when_filter = $8::jsonb, message_i18n = $9::jsonb, position = $10,
  is_enabled = $11, version = version + 1 WHERE workspace_id = $2 AND workflow_id = $3 AND id = $1 AND transition_id = $4`
)

func gateArgs(ws, wf uuid.UUID, g draft.Gate) []any {
	cfg := []byte(g.Config)
	if len(cfg) == 0 {
		cfg = []byte("{}")
	}
	return []any{g.ID, ws, wf, g.TransitionID, g.GateType, cfg, g.ConfigSchemaVersion, rawOrNil(g.WhenFilter), jsonOrNil(g.MessageI18n), g.Position, g.IsEnabled}
}

func writeGates(ctx context.Context, tx db.Tx, ws uuid.UUID, p Plan) error {
	var ss []stmt
	for _, g := range p.GatesRemoved {
		ss = append(ss, stmt{sqlDeleteGate, []any{ws, p.Workflow, g.ID}, false})
	}
	for _, g := range p.GatesAdded {
		ss = append(ss, stmt{sqlInsertGate, gateArgs(ws, p.Workflow, g), true})
	}
	for _, g := range p.GatesUpdated {
		ss = append(ss, stmt{sqlUpdateGate, gateArgs(ws, p.Workflow, g), true})
	}
	return run(ctx, tx, ss)
}
