package publish

import (
	"context"
	"fmt"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

// sqlStates: a status is blocked from revival (RULE-58) while a plan that is still to run (planned, queued, running) names it, as the status or as a
// replacement. The completed plan that deleted it does not block: a soft-deleted status is exactly what RULE-58 lets come back.
const sqlStates = `-- name: PubStatusStates :many
SELECT s.id, s.workflow_id, s.deleted_at IS NOT NULL,
  EXISTS (SELECT 1 FROM status_deletion_plans p WHERE p.workspace_id = s.workspace_id AND p.status IN ('planned', 'queued', 'running')
    AND (p.status_id = s.id OR p.replacements::text LIKE '%' || s.id::text || '%'))
FROM statuses s WHERE s.workspace_id = $1 AND s.id = ANY($2::uuid[])`

// StatusStates reads the rows behind the given ids; an id without a row is absent from the result.
func (PgStore) StatusStates(ctx context.Context, q db.Querier, ws uuid.UUID, ids []uuid.UUID) (map[uuid.UUID]StatusState, error) {
	out := map[uuid.UUID]StatusState{}
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := q.Query(ctx, sqlStates, ws, ids)
	if err != nil {
		return nil, fmt.Errorf("publish: load status states: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var id uuid.UUID
		var st StatusState
		if err := rows.Scan(&id, &st.Workflow, &st.Deleted, &st.Planned); err != nil {
			return nil, err
		}
		out[id] = st
	}
	return out, rows.Err()
}
