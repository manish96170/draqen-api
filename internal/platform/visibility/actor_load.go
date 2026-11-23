package visibility

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/authz"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/sqlb"
)

// ErrBadSnapshot: the snapshot loader returned nothing usable for the actor; the composer denies.
var ErrBadSnapshot = errors.New("visibility: bad actor snapshot")

// teamsFrag is the visible-teams query of 01 4.4 (all teams of the workspace with a visibility flag), built with sqlb.
func teamsFrag(ws, uid uuid.UUID, org any, assigned []string) sqlb.Fragment {
	return frag(func(b *sqlb.Builder) string {
		w, u, o, a := b.Arg(ws.String()), b.Arg(uid.String()), b.Arg(org), b.Arg(assigned)
		return "SELECT t.id, COALESCE(t.deleted_at IS NULL AND (" +
			"(t.is_private = false AND (t.organization_id IS NULL OR t.organization_id = " + o + "::uuid OR " + o + "::uuid IS NULL)) " +
			"OR EXISTS (SELECT 1 FROM team_members tm WHERE tm.workspace_id = " + w + "::uuid AND tm.team_id = t.id AND tm.user_id = " + u + "::uuid) " +
			"OR t.id = ANY(" + a + "::uuid[])), false) FROM teams t WHERE t.workspace_id = " + w + "::uuid"
	})
}

func isStaff(mt string) bool { return mt != "customer" && mt != "guest" }

// assignedTeams lists the teams of the unexpired team-scoped assignments with their descendants (team.inherit.access, as authz), and
// collects the role ids of every active assignment into ac.
func (c *composer) assignedTeams(ctx context.Context, q db.Querier, ac *ActorContext, now time.Time) ([]uuid.UUID, error) {
	var out []uuid.UUID
	var ws0 *authz.WorkspaceSnapshot
	for _, a := range ac.Snap.Assignments {
		if a.ExpiresAt != nil && !now.Before(*a.ExpiresAt) {
			continue
		}
		ac.RoleIDs = append(ac.RoleIDs, a.RoleID)
		if a.ScopeType != "team" || a.ScopeID == uuid.Nil {
			continue
		}
		if ws0 == nil {
			var err error
			if ws0, err = c.loader.Workspace(ctx, q, ac.Snap.WorkspaceID); err != nil {
				return nil, err
			}
		}
		out = append(out, a.ScopeID)
		for t, n := range ws0.Teams {
			if n.InheritAccess && slices.Contains(n.Ancestors, a.ScopeID) {
				out = append(out, t)
			}
		}
	}
	return out, nil
}

// load builds the context of one member: snapshot, role ids and (staff only) the visible and all teams of 01 4.4.
func (c *composer) load(ctx context.Context, q db.Querier, ws, uid uuid.UUID) (*ActorContext, error) {
	s, err := c.loader.Actor(ctx, q, ws, uid)
	if err != nil {
		return nil, err
	}
	if s == nil || s.WorkspaceID != ws || s.UserID != uid || s.MemberType == "" {
		return nil, ErrBadSnapshot
	}
	ac := &ActorContext{Snap: s}
	now := c.clk.Now()
	if s.BaseRoleID != uuid.Nil {
		ac.RoleIDs = append(ac.RoleIDs, s.BaseRoleID)
	}
	assigned, err := c.assignedTeams(ctx, q, ac, now)
	if err != nil {
		return nil, err
	}
	if !isStaff(s.MemberType) {
		return ac, nil
	}
	var org any
	if s.OrganizationID != uuid.Nil {
		org = s.OrganizationID.String()
	}
	tsql, targs := sqlb.Bind(teamsFrag(ws, uid, org, uuidStrings(assigned)), 1)
	rows, err := q.Query(ctx, tsql, targs...)
	if err != nil {
		return nil, fmt.Errorf("visibility: teams: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var id uuid.UUID
		var vis bool
		if err := rows.Scan(&id, &vis); err != nil {
			return nil, err
		}
		ac.All = append(ac.All, id)
		if vis {
			ac.Visible = append(ac.Visible, id)
		}
	}
	return ac, rows.Err()
}
