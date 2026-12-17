package teamtypes

import (
	"context"
	"fmt"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/ids"
)

const (
	sqlStatusLive = `-- name: TtStatusLive :one
SELECT EXISTS (SELECT 1 FROM statuses WHERE workspace_id = $1 AND id = $2 AND deleted_at IS NULL)`
	sqlTeamLive = `-- name: TtTeamLive :one
SELECT EXISTS (SELECT 1 FROM teams WHERE workspace_id = $1 AND id = $2 AND deleted_at IS NULL)`
	sqlHidden = `-- name: TtHidden :many
SELECT subject_type, role_id, group_id, member_type FROM status_visibility
WHERE workspace_id = $1 AND team_id = $2 AND status_id = $3 ORDER BY subject_type, role_id, group_id, member_type`
	sqlHiddenDelete = `-- name: TtHiddenDelete :exec
DELETE FROM status_visibility WHERE workspace_id = $1 AND team_id = $2 AND status_id = $3`
	sqlHiddenInsert = `-- name: TtHiddenInsert :exec
INSERT INTO status_visibility (id, workspace_id, team_id, status_id, subject_type, role_id, group_id, member_type)
VALUES ($1, $2, $3, $4, $5, $6, $7, nullif($8, ''))`
)

// PgVisStore is the VisStore over status_visibility.
type PgVisStore struct{}

var _ VisStore = PgVisStore{}

func (PgVisStore) StatusLive(ctx context.Context, q db.Querier, ws, status uuid.UUID) (bool, error) {
	return exists(ctx, q, sqlStatusLive, ws, status)
}

func (PgVisStore) TeamLive(ctx context.Context, q db.Querier, ws, team uuid.UUID) (bool, error) {
	return exists(ctx, q, sqlTeamLive, ws, team)
}

func exists(ctx context.Context, q db.Querier, sql string, ws, id uuid.UUID) (bool, error) {
	var ok bool
	err := q.QueryRow(ctx, sql, ws, id).Scan(&ok)
	return ok, wrap("check existence", err)
}

func (PgVisStore) Hidden(ctx context.Context, q db.Querier, ws, team, status uuid.UUID) ([]HiddenFor, error) {
	rows, err := q.Query(ctx, sqlHidden, ws, team, status)
	if err != nil {
		return nil, fmt.Errorf("teamtypes: read visibility: %w", err)
	}
	defer rows.Close()
	var out []HiddenFor
	for rows.Next() {
		var h HiddenFor
		var mt *string
		if err = rows.Scan(&h.SubjectType, &h.RoleID, &h.GroupID, &mt); err != nil {
			return nil, fmt.Errorf("teamtypes: scan visibility: %w", err)
		}
		if mt != nil {
			h.MemberType = *mt
		}
		out = append(out, h)
	}
	return out, rows.Err()
}

func (PgVisStore) Replace(ctx context.Context, q db.Querier, ws, team, status uuid.UUID, rows []HiddenFor) error {
	if _, err := q.Exec(ctx, sqlHiddenDelete, ws, team, status); err != nil {
		return fmt.Errorf("teamtypes: clear visibility: %w", err)
	}
	for _, h := range rows {
		if _, err := q.Exec(ctx, sqlHiddenInsert, ids.New(), ws, team, status, h.SubjectType, h.RoleID, h.GroupID, h.MemberType); err != nil {
			return fmt.Errorf("teamtypes: write visibility: %w", err)
		}
	}
	return nil
}
