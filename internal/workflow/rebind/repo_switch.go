package rebind

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

const (
	sqlLockTeam = `-- name: RbLockTeam :one
SELECT version FROM teams WHERE workspace_id = $1 AND id = $2 AND deleted_at IS NULL FOR UPDATE`
	sqlReadBinding = `-- name: RbReadBinding :one
SELECT issue_type_id, workflow_id, enabled, position, default_template_id, sla_policy_id, version
FROM team_issue_types WHERE workspace_id = $1 AND team_id = $2 AND issue_type_id = $3 FOR UPDATE`
	sqlSwitch = `-- name: RbSwitch :exec
UPDATE team_issue_types SET workflow_id = $4, version = version + 1
WHERE workspace_id = $1 AND team_id = $2 AND issue_type_id = $3`
)

// PgSwitch is the binding writer. Lock order: the team row, then the binding row, the same as the PUT handler.
type PgSwitch struct{}

func (PgSwitch) Switch(ctx context.Context, q db.Querier, ws, team, typ, from, to uuid.UUID) (Binding, bool, error) {
	var v int
	if err := q.QueryRow(ctx, sqlLockTeam, ws, team).Scan(&v); err != nil {
		return Binding{}, false, fmt.Errorf("rebind: lock team: %w", err)
	}
	var b Binding
	err := q.QueryRow(ctx, sqlReadBinding, ws, team, typ).Scan(&b.IssueTypeID, &b.WorkflowID, &b.Enabled, &b.Position, &b.DefaultTemplateID, &b.SLAPolicyID, &b.Version)
	if errors.Is(err, pgx.ErrNoRows) {
		return Binding{}, false, ErrBindingChanged
	}
	if err != nil {
		return Binding{}, false, fmt.Errorf("rebind: read binding: %w", err)
	}
	switch b.WorkflowID {
	case to:
		return b, false, nil
	case from:
	default:
		return Binding{}, false, ErrBindingChanged
	}
	if _, err = q.Exec(ctx, sqlSwitch, ws, team, typ, to); err != nil {
		return Binding{}, false, fmt.Errorf("rebind: switch binding: %w", err)
	}
	b.WorkflowID, b.Version = to, b.Version+1
	return b, true, nil
}

var _ Store = struct {
	PgBatches
	PgSwitch
}{}
