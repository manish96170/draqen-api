package publish

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

// Counts run under the transaction's row level security: an issue hidden from the actor by a security level is not counted. That cannot unpin a
// live status (a status leaves a workflow only through a completed plan, which Apply enforces), it only makes the count a lower bound (OPEN item).
const (
	sqlTeams = `-- name: PubTeams :many
SELECT team_id FROM team_issue_types WHERE workspace_id = $1 AND workflow_id = $2 AND enabled
UNION
SELECT id FROM teams WHERE workspace_id = $1 AND default_workflow_id = $2 AND deleted_at IS NULL AND archived_at IS NULL`
	sqlIssueCounts = `-- name: PubIssueCounts :many
SELECT status_id, count(*) FROM issues WHERE workspace_id = $1 AND status_id = ANY($2::uuid[]) GROUP BY status_id`
	sqlRefCounts = `-- name: PubRefCounts :many
SELECT target_id, count(*) FROM config_references WHERE workspace_id = $1 AND target_type = 'status' AND target_id = ANY($2::uuid[]) GROUP BY target_id`
	sqlRolesExist = `-- name: PubRolesExist :many
SELECT id FROM roles WHERE workspace_id = $1 AND id = ANY($2::uuid[]) AND deleted_at IS NULL`
	sqlGroupsExist = `-- name: PubGroupsExist :many
SELECT id FROM groups WHERE workspace_id = $1 AND id = ANY($2::uuid[]) AND archived_at IS NULL`
)

func (PgStore) Teams(ctx context.Context, q db.Querier, ws, wf uuid.UUID) ([]uuid.UUID, error) {
	rows, err := q.Query(ctx, sqlTeams, ws, wf)
	if err != nil {
		return nil, fmt.Errorf("publish: load teams: %w", err)
	}
	return collectIDs(rows)
}

func (PgStore) IssueCounts(ctx context.Context, q db.Querier, ws uuid.UUID, ids []uuid.UUID) (map[uuid.UUID]int, error) {
	return counts(ctx, q, sqlIssueCounts, ws, ids)
}

func (PgStore) References(ctx context.Context, q db.Querier, ws uuid.UUID, ids []uuid.UUID) (map[uuid.UUID]int, error) {
	return counts(ctx, q, sqlRefCounts, ws, ids)
}

func (PgStore) RolesExist(ctx context.Context, q db.Querier, ws uuid.UUID, ids []uuid.UUID) (map[uuid.UUID]bool, error) {
	return exists(ctx, q, sqlRolesExist, ws, ids)
}

func (PgStore) GroupsExist(ctx context.Context, q db.Querier, ws uuid.UUID, ids []uuid.UUID) (map[uuid.UUID]bool, error) {
	return exists(ctx, q, sqlGroupsExist, ws, ids)
}

// counts returns an explicit entry for every id (0 when no row counted), so a missing key can only mean "not asked".
func counts(ctx context.Context, q db.Querier, sql string, ws uuid.UUID, ids []uuid.UUID) (map[uuid.UUID]int, error) {
	out := make(map[uuid.UUID]int, len(ids))
	for _, id := range ids {
		out[id] = 0
	}
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := q.Query(ctx, sql, ws, ids)
	if err != nil {
		return nil, fmt.Errorf("publish: count: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var id uuid.UUID
		var n int
		if err := rows.Scan(&id, &n); err != nil {
			return nil, err
		}
		out[id] = n
	}
	return out, rows.Err()
}

func exists(ctx context.Context, q db.Querier, sql string, ws uuid.UUID, ids []uuid.UUID) (map[uuid.UUID]bool, error) {
	out := map[uuid.UUID]bool{}
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := q.Query(ctx, sql, ws, ids)
	if err != nil {
		return nil, fmt.Errorf("publish: existence: %w", err)
	}
	found, err := collectIDs(rows)
	for _, id := range found {
		out[id] = true
	}
	return out, err
}

func collectIDs(rows pgx.Rows) ([]uuid.UUID, error) {
	defer rows.Close()
	var out []uuid.UUID
	for rows.Next() {
		var id uuid.UUID
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}
