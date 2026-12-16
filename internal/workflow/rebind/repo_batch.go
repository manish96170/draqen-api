package rebind

import (
	"context"
	"fmt"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

// The batch reads every issue of the (team, type), archived and deleted ones included: a restore must never land in a status of the old
// workflow. Lock order: no row lock here, the mover takes the issue rows (step 3) and the status rows (step 2) itself.
const sqlNextBatch = `-- name: RbNextBatch :many
-- visibility:exempt system job; the job moves every issue of the type regardless of who may see it
SELECT i.id, i.status_id FROM issues i
WHERE i.workspace_id = $1 AND i.team_id = $2 AND i.issue_type_id = $3
  AND NOT EXISTS (SELECT 1 FROM statuses s WHERE s.workspace_id = i.workspace_id AND s.id = i.status_id AND s.workflow_id = $4 AND s.deleted_at IS NULL)
ORDER BY i.id LIMIT $5`

// Used lists the statuses outside toWorkflow that hold issues of the (team, type), with their counts (RULE-29 required_mapping).
// visibility:exempt a count of every issue, restricted ones included, is what the mapping must cover; it names no issue.
const sqlUsed = `-- name: RbUsed :many
-- visibility:exempt a count of every issue of the type, restricted ones included, names no issue
SELECT i.status_id, count(*) FROM issues i
WHERE i.workspace_id = $1 AND i.team_id = $2 AND i.issue_type_id = $3
  AND NOT EXISTS (SELECT 1 FROM statuses s WHERE s.workspace_id = i.workspace_id AND s.id = i.status_id AND s.workflow_id = $4 AND s.deleted_at IS NULL)
GROUP BY i.status_id ORDER BY i.status_id`

// PgBatches is the batch reader over issues.
type PgBatches struct{}

func (PgBatches) NextBatch(ctx context.Context, q db.Querier, ws, team, typ, toWorkflow uuid.UUID, limit int) ([]Issue, error) {
	rows, err := q.Query(ctx, sqlNextBatch, ws, team, typ, toWorkflow, limit)
	if err != nil {
		return nil, fmt.Errorf("rebind: next batch: %w", err)
	}
	defer rows.Close()
	var out []Issue
	for rows.Next() {
		var i Issue
		if err = rows.Scan(&i.ID, &i.StatusID); err != nil {
			return nil, fmt.Errorf("rebind: scan issue: %w", err)
		}
		out = append(out, i)
	}
	return out, rows.Err()
}

func (PgBatches) Used(ctx context.Context, q db.Querier, ws, team, typ, toWorkflow uuid.UUID) ([]Used, error) {
	rows, err := q.Query(ctx, sqlUsed, ws, team, typ, toWorkflow)
	if err != nil {
		return nil, fmt.Errorf("rebind: used statuses: %w", err)
	}
	defer rows.Close()
	var out []Used
	for rows.Next() {
		var u Used
		if err = rows.Scan(&u.StatusID, &u.Count); err != nil {
			return nil, fmt.Errorf("rebind: scan used status: %w", err)
		}
		out = append(out, u)
	}
	return out, rows.Err()
}
