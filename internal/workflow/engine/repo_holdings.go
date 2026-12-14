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
	// Live assignments (not revoked, not expired) at workspace scope or at the team's scope (own or inherited), direct or through a group of the user.
	sqlRoles = `-- name: WfRoles :many
SELECT role_id FROM role_assignments
WHERE workspace_id = $1 AND revoked_at IS NULL AND (expires_at IS NULL OR expires_at > now())
  AND (scope_type = 'workspace' OR (scope_type = 'team' AND (scope_id = $3
    OR ($4 AND scope_id IN (SELECT ancestor_id FROM team_closure WHERE workspace_id = $1 AND descendant_id = $3 AND ancestor_id <> descendant_id)))))
  AND ((subject_type = 'user' AND user_id = $2)
    OR (subject_type = 'group' AND group_id IN (SELECT group_id FROM group_members WHERE workspace_id = $1 AND user_id = $2)))`
	sqlGroups = `-- name: WfGroups :many
SELECT group_id FROM group_members WHERE workspace_id = $1 AND user_id = $2`
)

// PgHoldings is the HoldingsReader over the identity tables (workspace_members, role_assignments, group_members). It is the pgx source of
// the AclReader contract: the identity module has no reader port yet (OPEN in the PR).
//
// Team-scoped assignments cover the team itself and, when the team's setting team.inherit.access is true, its ancestors' scope (team_closure;
// 01 4.2 step 7, the same rule as authz.scopeMatch: the resource team's own setting decides). The inheritance resolver is mandatory: build it with
// NewPgHoldings (production passes SettingsInherit). The zero value is unusable and every read on it fails closed with ErrNoInheritResolver, so an
// inherited deny can never be dropped silently.
type PgHoldings struct{ inherit InheritFunc }

// NewPgHoldings rejects a nil resolver.
func NewPgHoldings(inherit InheritFunc) (*PgHoldings, error) {
	if inherit == nil {
		return nil, ErrNoInheritResolver
	}
	return &PgHoldings{inherit: inherit}, nil
}

var _ HoldingsReader = (*PgHoldings)(nil)

// Holdings returns the zero value for a user that is not an active member: such a user holds nothing, so no allow subject matches.
func (p *PgHoldings) Holdings(ctx context.Context, q db.Querier, ws, user, team uuid.UUID) (Holdings, error) {
	if p == nil || p.inherit == nil {
		return Holdings{}, ErrNoInheritResolver
	}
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
	inherit, err := p.inherit(ctx, q, ws, team)
	if err != nil {
		return Holdings{}, fmt.Errorf("workflow: read team.inherit.access: %w", err)
	}
	if err = collect(ctx, q, sqlRoles, h.Roles, ws, user, team, inherit); err != nil {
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
