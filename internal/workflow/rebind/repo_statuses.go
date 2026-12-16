package rebind

import (
	"context"
	"fmt"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/workflow/engine"
)

const sqlStatuses = `-- name: RbStatuses :many
SELECT id, category, coalesce(system_key, ''), is_default, sort_key, name_default
FROM statuses WHERE workspace_id = $1 AND workflow_id = $2 AND deleted_at IS NULL ORDER BY sort_key, id`

// PgStatuses is the StatusReader over the statuses table.
type PgStatuses struct{}

var _ StatusReader = PgStatuses{}

func (PgStatuses) Statuses(ctx context.Context, q db.Querier, ws, wf uuid.UUID) ([]*engine.Status, error) {
	rows, err := q.Query(ctx, sqlStatuses, ws, wf)
	if err != nil {
		return nil, fmt.Errorf("rebind: load statuses: %w", err)
	}
	defer rows.Close()
	var out []*engine.Status
	for rows.Next() {
		st := &engine.Status{}
		if err = rows.Scan(&st.ID, &st.Category, &st.SystemKey, &st.IsDefault, &st.SortKey, &st.Name); err != nil {
			return nil, fmt.Errorf("rebind: scan status: %w", err)
		}
		out = append(out, st)
	}
	return out, rows.Err()
}
