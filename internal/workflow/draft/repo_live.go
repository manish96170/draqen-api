package draft

import (
	"context"
	"fmt"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

const (
	sqlLiveStatuses = `-- name: DraftLiveStatuses :many
SELECT id FROM statuses WHERE workspace_id = $1 AND workflow_id = $2 AND deleted_at IS NULL`
	sqlDonePlans = `-- name: DraftDonePlans :many
SELECT id, status_id FROM status_deletion_plans WHERE workspace_id = $1 AND workflow_id = $2 AND status = 'completed'`
)

// PgLive is the Live over the workflow tables. RLS isolates the workspace; the predicate is the belt of F06 6.
type PgLive struct{}

var _ Live = PgLive{}

func (PgLive) PublishedStatuses(ctx context.Context, q db.Querier, ws, wf uuid.UUID) (map[uuid.UUID]bool, error) {
	rows, err := q.Query(ctx, sqlLiveStatuses, ws, wf)
	if err != nil {
		return nil, fmt.Errorf("draft: load live statuses: %w", err)
	}
	defer rows.Close()
	out := map[uuid.UUID]bool{}
	for rows.Next() {
		var id uuid.UUID
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out[id] = true
	}
	return out, rows.Err()
}

func (PgLive) CompletedPlans(ctx context.Context, q db.Querier, ws, wf uuid.UUID) (map[uuid.UUID]uuid.UUID, error) {
	rows, err := q.Query(ctx, sqlDonePlans, ws, wf)
	if err != nil {
		return nil, fmt.Errorf("draft: load plans: %w", err)
	}
	defer rows.Close()
	out := map[uuid.UUID]uuid.UUID{}
	for rows.Next() {
		var plan, st uuid.UUID
		if err := rows.Scan(&plan, &st); err != nil {
			return nil, err
		}
		out[plan] = st
	}
	return out, rows.Err()
}
