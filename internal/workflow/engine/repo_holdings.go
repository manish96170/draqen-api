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
	sqlMember = `-- name: WfMember :one
SELECT member_type, role_id FROM workspace_members WHERE workspace_id = $1 AND user_id = $2 AND status = 'active'`
	// Live assignments (not revoked, not expired) at workspace scope or at the team's own scope, direct or through a group of the user.
	sqlRoles = `-- name: WfRoles :many
SELECT role_id FROM role_assignments
WHERE workspace_id = $1 AND revoked_at IS NULL AND (expires_at IS NULL OR expires_at > now())
  AND (scope_type = 'workspace' OR (scope_type = 'team' AND scope_id = $3))
  AND ((subject_type = 'user' AND user_id = $2)
    OR (subject_type = 'group' AND group_id IN (SELECT group_id FROM group_members WHERE workspace_id = $1 AND user_id = $2)))`
	sqlGroups = `-- name: WfGroups :many
SELECT group_id FROM group_members WHERE workspace_id = $1 AND user_id = $2`
)

// PgHoldings is the HoldingsReader over the identity tables (workspace_members, role_assignments, group_members). It is the pgx source of
// the AclReader contract: the identity module has no reader port yet (OPEN in the PR).
type PgHoldings struct{}

var _ HoldingsReader = PgHoldings{}

// Holdings returns the zero value for a user that is not an active member: such a user holds nothing, so no allow subject matches.
func (PgHoldings) Holdings(ctx context.Context, q db.Querier, ws, user, team uuid.UUID) (Holdings, error) {
	h := Holdings{Roles: map[uuid.UUID]bool{}, Groups: map[uuid.UUID]bool{}}
	var base uuid.UUID
	err := q.QueryRow(ctx, sqlMember, ws, user).Scan(&h.MemberType, &base)
	if errors.Is(err, pgx.ErrNoRows) {
		return Holdings{}, nil
	}
	if err != nil {
		return Holdings{}, fmt.Errorf("workflow: read member: %w", err)
	}
	h.Roles[base] = true
	if err = collect(ctx, q, sqlRoles, h.Roles, ws, user, team); err != nil {
		return Holdings{}, err
	}
	if err = collect(ctx, q, sqlGroups, h.Groups, ws, user); err != nil {
		return Holdings{}, err
	}
	return h, nil
}

func collect(ctx context.Context, q db.Querier, sql string, into map[uuid.UUID]bool, args ...any) error {
	rows, err := q.Query(ctx, sql, args...)
	if err != nil {
		return fmt.Errorf("workflow: read holdings: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var id uuid.UUID
		if err = rows.Scan(&id); err != nil {
			return fmt.Errorf("workflow: scan holdings: %w", err)
		}
		into[id] = true
	}
	return rows.Err()
}
