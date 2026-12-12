package gates

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

// sqlLoadEdges reads the exact edge (from = $4) and the wildcard edge (from IS NULL) into $3 with their enabled gates. A NULL $4 (create)
// matches the wildcard only. Gates of a disabled edge are not read (RULE-16). Index: ix_workflow_transitions_entry, ix_workflow_gates_fetch.
const sqlLoadEdges = `-- name: GateLoadEdges :many
SELECT t.id, t.from_status_id, t.is_enabled,
       g.id, g.gate_type, g.config, g.config_schema_version, g.when_filter, g.message_i18n, g.position
FROM workflow_transitions t
LEFT JOIN workflow_gates g ON g.workspace_id = t.workspace_id AND g.transition_id = t.id AND g.is_enabled AND t.is_enabled
WHERE t.workspace_id = $1 AND t.workflow_id = $2 AND t.to_status_id = $3
  AND (t.from_status_id IS NULL OR t.from_status_id = $4::uuid)
ORDER BY t.id, g.position, g.id`

// PgLoader is the Loader over workflow_transitions and workflow_gates. It runs on the querier of a tenant transaction; RLS isolates the workspace.
type PgLoader struct{}

var _ Loader = PgLoader{}

func (PgLoader) Load(ctx context.Context, q db.Querier, ws, wf uuid.UUID, from *uuid.UUID, to uuid.UUID) (exact, wild *EdgeGates, err error) {
	rows, err := q.Query(ctx, sqlLoadEdges, ws, wf, to, from)
	if err != nil {
		return nil, nil, fmt.Errorf("gates: load edges: %w", err)
	}
	defer rows.Close()
	edges := map[uuid.UUID]*EdgeGates{}
	for rows.Next() {
		var (
			tid     uuid.UUID
			tfrom   *uuid.UUID
			enabled bool
			gid     *uuid.UUID
			typ     *string
			cfg     []byte
			ver     *int
			when    []byte
			msg     []byte
			pos     *int
		)
		if err = rows.Scan(&tid, &tfrom, &enabled, &gid, &typ, &cfg, &ver, &when, &msg, &pos); err != nil {
			return nil, nil, fmt.Errorf("gates: scan edge: %w", err)
		}
		e := edges[tid]
		if e == nil {
			e = &EdgeGates{Enabled: enabled}
			edges[tid] = e
			if tfrom == nil {
				wild = e
			} else {
				exact = e
			}
		}
		if gid == nil {
			continue
		}
		g := Gate{ID: *gid, Type: *typ, Config: cfg, SchemaVersion: *ver, WhenFilter: when, Position: *pos, Enabled: true}
		if len(msg) > 0 {
			_ = json.Unmarshal(msg, &g.MessageI18n)
		}
		e.Gates = append(e.Gates, g)
	}
	if err = rows.Err(); err != nil {
		return nil, nil, fmt.Errorf("gates: read edges: %w", err)
	}
	return exact, wild, nil
}
