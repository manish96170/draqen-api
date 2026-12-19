package teamtypes

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/workflow/rebind"
)

const (
	sqlTeam = `-- name: TtTeam :one
SELECT default_workflow_id, version FROM teams WHERE workspace_id = $1 AND id = $2 AND deleted_at IS NULL`
	sqlTeamLock = `-- name: TtTeamLock :one
SELECT default_workflow_id, version FROM teams WHERE workspace_id = $1 AND id = $2 AND deleted_at IS NULL FOR UPDATE`
	sqlRows = `-- name: TtRows :many
SELECT issue_type_id, workflow_id, enabled, position, default_template_id, sla_policy_id, version
FROM team_issue_types WHERE workspace_id = $1 AND team_id = $2 ORDER BY position, issue_type_id`
	sqlInsert = `-- name: TtInsert :exec
INSERT INTO team_issue_types (workspace_id, team_id, issue_type_id, workflow_id, enabled, position, default_template_id, sla_policy_id)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`
	sqlUpdate = `-- name: TtUpdate :exec
UPDATE team_issue_types SET workflow_id = $4, enabled = $5, position = $6, default_template_id = $7, sla_policy_id = $8, version = version + 1
WHERE workspace_id = $1 AND team_id = $2 AND issue_type_id = $3`
	sqlTouch = `-- name: TtTouch :exec
UPDATE teams SET default_workflow_id = coalesce($3, default_workflow_id), version = version + 1 WHERE workspace_id = $1 AND id = $2`
	sqlMissingTypes = `-- name: TtMissingTypes :many
SELECT u FROM unnest($2::uuid[]) AS u
WHERE NOT EXISTS (SELECT 1 FROM issue_types t WHERE t.workspace_id = $1 AND t.id = u AND t.archived_at IS NULL)`
	sqlMissingWorkflows = `-- name: TtMissingWorkflows :many
SELECT u FROM unnest($2::uuid[]) AS u
WHERE NOT EXISTS (SELECT 1 FROM workflows w WHERE w.workspace_id = $1 AND w.id = u AND w.archived_at IS NULL)`
	sqlRebindActive = `-- name: TtRebindActive :one
SELECT EXISTS (SELECT 1 FROM jobs WHERE workspace_id = $1 AND kind = 'workflow.rebind_run' AND idempotency_key = $2 AND state IN ('queued', 'running'))`
)

// PgStore is the Store over team_issue_types, teams, issue_types, workflows and jobs.
type PgStore struct{}

var _ Store = PgStore{}

func (PgStore) Team(ctx context.Context, q db.Querier, ws, team uuid.UUID, lock bool) (Team, error) {
	var t Team
	var err error
	if lock {
		err = q.QueryRow(ctx, sqlTeamLock, ws, team).Scan(&t.DefaultWorkflowID, &t.Version)
	} else {
		err = q.QueryRow(ctx, sqlTeam, ws, team).Scan(&t.DefaultWorkflowID, &t.Version)
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return Team{}, ErrTeamNotFound
	}
	if err != nil {
		return Team{}, fmt.Errorf("teamtypes: read team: %w", err)
	}
	return t, nil
}

func (PgStore) Rows(ctx context.Context, q db.Querier, ws, team uuid.UUID) ([]Row, error) {
	rows, err := q.Query(ctx, sqlRows, ws, team)
	if err != nil {
		return nil, fmt.Errorf("teamtypes: read rows: %w", err)
	}
	defer rows.Close()
	var out []Row
	for rows.Next() {
		var r Row
		if err = rows.Scan(&r.IssueTypeID, &r.WorkflowID, &r.Enabled, &r.Position, &r.DefaultTemplateID, &r.SLAPolicyID, &r.Version); err != nil {
			return nil, fmt.Errorf("teamtypes: scan row: %w", err)
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (PgStore) Insert(ctx context.Context, q db.Querier, ws, team uuid.UUID, r Row) error {
	_, err := q.Exec(ctx, sqlInsert, ws, team, r.IssueTypeID, r.WorkflowID, r.Enabled, r.Position, r.DefaultTemplateID, r.SLAPolicyID)
	return wrap("insert row", err)
}

func (PgStore) Update(ctx context.Context, q db.Querier, ws, team uuid.UUID, r Row) error {
	_, err := q.Exec(ctx, sqlUpdate, ws, team, r.IssueTypeID, r.WorkflowID, r.Enabled, r.Position, r.DefaultTemplateID, r.SLAPolicyID)
	return wrap("update row", err)
}

func (PgStore) Touch(ctx context.Context, q db.Querier, ws, team uuid.UUID, wf *uuid.UUID) error {
	_, err := q.Exec(ctx, sqlTouch, ws, team, wf)
	return wrap("touch team", err)
}

func (PgStore) MissingTypes(ctx context.Context, q db.Querier, ws uuid.UUID, ids []uuid.UUID) ([]uuid.UUID, error) {
	return missing(ctx, q, sqlMissingTypes, ws, ids)
}

func (PgStore) MissingWorkflows(ctx context.Context, q db.Querier, ws uuid.UUID, ids []uuid.UUID) ([]uuid.UUID, error) {
	return missing(ctx, q, sqlMissingWorkflows, ws, ids)
}

func (PgStore) RebindActive(ctx context.Context, q db.Querier, ws, team, typ uuid.UUID) (bool, error) {
	var on bool
	err := q.QueryRow(ctx, sqlRebindActive, ws, rebind.DedupeKey(team, typ)).Scan(&on)
	return on, wrap("read rebind job", err)
}

func missing(ctx context.Context, q db.Querier, sql string, ws uuid.UUID, ids []uuid.UUID) ([]uuid.UUID, error) {
	rows, err := q.Query(ctx, sql, ws, ids)
	if err != nil {
		return nil, fmt.Errorf("teamtypes: check references: %w", err)
	}
	defer rows.Close()
	var out []uuid.UUID
	for rows.Next() {
		var id uuid.UUID
		if err = rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("teamtypes: scan reference: %w", err)
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

func wrap(what string, err error) error {
	if err != nil {
		return fmt.Errorf("teamtypes: %s: %w", what, err)
	}
	return nil
}
