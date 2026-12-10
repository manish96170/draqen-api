package authzcache

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/manish96170/draqen-api/internal/platform/authz"
	"github.com/manish96170/draqen-api/internal/platform/db"
)

const (
	memberSQL = `SELECT m.member_type, m.status, m.role_id, m.customer_id, m.organization_id, m.expires_at, (r.system_key = 'owner')
FROM workspace_members m JOIN roles r ON r.workspace_id = m.workspace_id AND r.id = m.role_id AND r.deleted_at IS NULL
WHERE m.workspace_id = $1 AND m.user_id = $2`
	groupsSQL = `SELECT gm.group_id FROM group_members gm
JOIN groups g ON g.workspace_id = gm.workspace_id AND g.id = gm.group_id AND g.archived_at IS NULL
WHERE gm.workspace_id = $1 AND gm.user_id = $2 ORDER BY gm.group_id`
	assignmentsSQL = `SELECT a.id, a.role_id, a.scope_type, a.scope_id, a.access_level, a.source, a.expires_at, a.group_id
FROM role_assignments a JOIN roles r ON r.workspace_id = a.workspace_id AND r.id = a.role_id AND r.deleted_at IS NULL
WHERE a.workspace_id = $1 AND a.revoked_at IS NULL AND (a.expires_at IS NULL OR a.expires_at > $3)
 AND ((a.subject_type = 'user' AND a.user_id = $2) OR (a.subject_type = 'group' AND a.group_id IN (
   SELECT gm.group_id FROM group_members gm JOIN groups g ON g.workspace_id = gm.workspace_id AND g.id = gm.group_id AND g.archived_at IS NULL
   WHERE gm.workspace_id = $1 AND gm.user_id = $2)))
ORDER BY a.id`
)

// buildActor reads the member row, the groups and the live assignments of one member. A member who is not active (suspended, removed,
// pending, placeholder) or who has no row gets a deny snapshot without grants: the gate of the engine answers user_suspended. now cuts off
// expired assignments; the engine checks expiry again at use.
func (l *Loader) buildActor(ctx context.Context, q db.Querier, ws, user uuid.UUID, p probe, now time.Time) (*authz.ActorSnapshot, error) {
	s := &authz.ActorSnapshot{WorkspaceID: ws, UserID: user, Epochs: p.epochs(), UserStatus: p.userStatus}
	var org, cust, role *uuid.UUID
	err := q.QueryRow(ctx, memberSQL, ws, user).Scan(&s.MemberType, &s.Status, &role, &cust, &org, &s.ExpiresAt, &s.IsOwner)
	if errors.Is(err, pgx.ErrNoRows) {
		s.Status, s.MemberType = "removed", "guest"
		return s, nil
	}
	if err != nil {
		return nil, err
	}
	if s.Status != "active" {
		s.IsOwner = false
		return s, nil
	}
	s.BaseRoleID, s.CustomerID, s.OrganizationID = deref(role), deref(cust), deref(org)
	if s.GroupIDs, err = readGroups(ctx, q, ws, user); err != nil {
		return nil, err
	}
	s.Assignments, err = readAssignments(ctx, q, ws, user, now)
	return s, err
}

func deref(u *uuid.UUID) uuid.UUID {
	if u == nil {
		return uuid.Nil
	}
	return *u
}

func readGroups(ctx context.Context, q db.Querier, ws, user uuid.UUID) ([]uuid.UUID, error) {
	rows, err := q.Query(ctx, groupsSQL, ws, user)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []uuid.UUID
	for rows.Next() {
		var g uuid.UUID
		if err := rows.Scan(&g); err != nil {
			return nil, err
		}
		out = append(out, g)
	}
	return out, rows.Err()
}

func readAssignments(ctx context.Context, q db.Querier, ws, user uuid.UUID, now time.Time) ([]authz.Assignment, error) {
	rows, err := q.Query(ctx, assignmentsSQL, ws, user, now)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []authz.Assignment
	for rows.Next() {
		var a authz.Assignment
		var scope, group *uuid.UUID
		var level *string
		if err := rows.Scan(&a.ID, &a.RoleID, &a.ScopeType, &scope, &level, &a.Source, &a.ExpiresAt, &group); err != nil {
			return nil, err
		}
		a.ScopeID, a.GroupID = deref(scope), deref(group)
		if level != nil {
			a.AccessLevel = *level
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// cloneActor copies what a caller could mutate; cached snapshots are shared and never handed out.
func cloneActor(s *authz.ActorSnapshot) *authz.ActorSnapshot {
	c := *s
	c.ExpiresAt = copyTime(s.ExpiresAt)
	c.GroupIDs = append([]uuid.UUID(nil), s.GroupIDs...)
	c.Assignments = make([]authz.Assignment, len(s.Assignments))
	for i, a := range s.Assignments {
		a.ExpiresAt = copyTime(a.ExpiresAt)
		c.Assignments[i] = a
	}
	return &c
}

func copyTime(t *time.Time) *time.Time {
	if t == nil {
		return nil
	}
	c := *t
	return &c
}

// earliest is the first moment a cached actor snapshot stops being true by itself: the member's or an assignment's expiry.
func earliest(s *authz.ActorSnapshot) time.Time {
	var first time.Time
	if s.ExpiresAt != nil {
		first = *s.ExpiresAt
	}
	for _, a := range s.Assignments {
		if a.ExpiresAt != nil && (first.IsZero() || a.ExpiresAt.Before(first)) {
			first = *a.ExpiresAt
		}
	}
	return first
}
