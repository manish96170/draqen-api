package engine

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

const (
	sqlBinding = `-- name: WfBinding :one
SELECT workflow_id, enabled FROM team_issue_types WHERE workspace_id = $1 AND team_id = $2 AND issue_type_id = $3`
	sqlStatuses = `-- name: WfStatuses :many
SELECT id, category, coalesce(system_key, ''), is_default, sort_key, name_default, customer_label
FROM statuses WHERE workspace_id = $1 AND workflow_id = $2 AND deleted_at IS NULL ORDER BY sort_key, id`
	// ix_workflow_transitions_entry; disabled edges are never loaded (RULE-9).
	sqlEdges = `-- name: WfEdges :many
SELECT t.id, t.from_status_id, t.to_status_id, t.access_mode = 'restricted', a.subject_type, a.role_id, a.group_id, a.member_type, a.effect
FROM workflow_transitions t
LEFT JOIN workflow_transition_acl a ON a.workspace_id = t.workspace_id AND a.transition_id = t.id
WHERE t.workspace_id = $1 AND t.workflow_id = $2 AND t.is_enabled
ORDER BY t.id, a.id`
	sqlLockStatus = `-- name: WfLockStatus :one
SELECT workflow_id FROM statuses WHERE workspace_id = $1 AND id = $2 AND deleted_at IS NULL FOR KEY SHARE`
	sqlVisibility = `-- name: WfVisibility :many
SELECT v.status_id, v.subject_type, v.role_id, v.group_id, v.member_type
FROM status_visibility v JOIN statuses s ON s.workspace_id = v.workspace_id AND s.id = v.status_id AND s.deleted_at IS NULL
WHERE v.workspace_id = $1 AND v.team_id = $2`
	sqlEpoch = `-- name: WfEpoch :one
SELECT workflow_epoch FROM config_epochs WHERE workspace_id = $1`
)

// PgRepo is the Repo and the Epochs over the workflow, config and identity tables. RLS isolates the workspace; the explicit predicate is the
// belt of F06 6 (every handler resolves ids through WHERE workspace_id = $ws).
type PgRepo struct{}

var (
	_ Repo   = PgRepo{}
	_ Epochs = PgRepo{}
)

func (PgRepo) Workflow(ctx context.Context, q db.Querier, ws uuid.UUID) (int64, error) {
	var n int64
	err := q.QueryRow(ctx, sqlEpoch, ws).Scan(&n)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, nil
	}
	return n, err
}

// Binding returns a disabled binding for a missing row (RULE-28: not usable either way).
func (PgRepo) Binding(ctx context.Context, q db.Querier, ws, team, typ uuid.UUID) (Binding, error) {
	var b Binding
	err := q.QueryRow(ctx, sqlBinding, ws, team, typ).Scan(&b.WorkflowID, &b.Enabled)
	if errors.Is(err, pgx.ErrNoRows) {
		return Binding{}, nil
	}
	return b, err
}

func (PgRepo) LockStatus(ctx context.Context, q db.Querier, ws, status uuid.UUID) (uuid.UUID, bool, error) {
	var wf uuid.UUID
	err := q.QueryRow(ctx, sqlLockStatus, ws, status).Scan(&wf)
	if errors.Is(err, pgx.ErrNoRows) {
		return uuid.Nil, false, nil
	}
	return wf, err == nil, err
}

func (PgRepo) Load(ctx context.Context, q db.Querier, ws, wf uuid.UUID) (*Snapshot, error) {
	sts, err := loadStatuses(ctx, q, ws, wf)
	if err != nil {
		return nil, err
	}
	if len(sts) == 0 {
		return nil, fmt.Errorf("%w: %s", ErrWorkflowNotFound, wf)
	}
	edges, err := loadEdges(ctx, q, ws, wf)
	if err != nil {
		return nil, err
	}
	return NewSnapshot(wf, 0, sts, edges), nil
}

func loadStatuses(ctx context.Context, q db.Querier, ws, wf uuid.UUID) ([]*Status, error) {
	rows, err := q.Query(ctx, sqlStatuses, ws, wf)
	if err != nil {
		return nil, fmt.Errorf("workflow: load statuses: %w", err)
	}
	defer rows.Close()
	var out []*Status
	for rows.Next() {
		st := &Status{}
		if err = rows.Scan(&st.ID, &st.Category, &st.SystemKey, &st.IsDefault, &st.SortKey, &st.Name, &st.CustomerLabel); err != nil {
			return nil, fmt.Errorf("workflow: scan status: %w", err)
		}
		out = append(out, st)
	}
	return out, rows.Err()
}

func (PgRepo) Visibility(ctx context.Context, q db.Querier, ws, team uuid.UUID) ([]HiddenRow, error) {
	rows, err := q.Query(ctx, sqlVisibility, ws, team)
	if err != nil {
		return nil, fmt.Errorf("workflow: load visibility: %w", err)
	}
	defer rows.Close()
	var out []HiddenRow
	for rows.Next() {
		var r HiddenRow
		var role, group *uuid.UUID
		var mt *string
		if err = rows.Scan(&r.StatusID, &r.Subject.Kind, &role, &group, &mt); err != nil {
			return nil, fmt.Errorf("workflow: scan visibility: %w", err)
		}
		r.Subject.ID = firstID(role, group)
		if mt != nil {
			r.Subject.MemberType = *mt
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func firstID(ids ...*uuid.UUID) uuid.UUID {
	for _, id := range ids {
		if id != nil {
			return *id
		}
	}
	return uuid.Nil
}
