package authzcache

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/authz"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/settings"
)

const (
	rolesSQL = `SELECT id, member_type, base_role_id, is_protected FROM roles WHERE workspace_id = $1 AND deleted_at IS NULL ORDER BY id`
	cellsSQL = `SELECT p.id, p.role_id, p.permission, p.effect, p.condition, p.scope_type, p.scope_id, p.orphaned_at
FROM role_permissions p JOIN roles r ON r.workspace_id = p.workspace_id AND r.id = p.role_id AND r.deleted_at IS NULL
WHERE p.workspace_id = $1 ORDER BY p.role_id, p.id`
	teamsSQL = `SELECT t.id, c.ancestor_id FROM teams t
LEFT JOIN team_closure c ON c.workspace_id = t.workspace_id AND c.descendant_id = t.id AND c.ancestor_id <> t.id
WHERE t.workspace_id = $1 AND t.deleted_at IS NULL ORDER BY t.id, c.depth DESC`
)

// buildWorkspace reads roles with their cells (base chains stay unflattened: the engine flattens), teams with their ancestors and the
// team.inherit.access setting. Transition edges (03 workflow_transition_acl) have no table yet and stay empty.
func (l *Loader) buildWorkspace(ctx context.Context, q db.Querier, ws uuid.UUID, p probe) (*authz.WorkspaceSnapshot, error) {
	s := &authz.WorkspaceSnapshot{WorkspaceID: ws, RolesEpoch: p.roles, Status: p.wsStatus, Teams: map[uuid.UUID]authz.TeamNode{}}
	idx, err := readRoles(ctx, q, ws, s)
	if err != nil {
		return nil, err
	}
	if err := readCells(ctx, q, ws, s, idx); err != nil {
		return nil, err
	}
	return s, l.readTeams(ctx, q, ws, s)
}

func readRoles(ctx context.Context, q db.Querier, ws uuid.UUID, s *authz.WorkspaceSnapshot) (map[uuid.UUID]int, error) {
	rows, err := q.Query(ctx, rolesSQL, ws)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	idx := map[uuid.UUID]int{}
	for rows.Next() {
		var r authz.Role
		var base *uuid.UUID
		if err := rows.Scan(&r.ID, &r.MemberType, &base, &r.Protected); err != nil {
			return nil, err
		}
		if base != nil {
			r.BaseID = *base
		}
		idx[r.ID] = len(s.Roles)
		s.Roles = append(s.Roles, r)
	}
	return idx, rows.Err()
}

func readCells(ctx context.Context, q db.Querier, ws uuid.UUID, s *authz.WorkspaceSnapshot, idx map[uuid.UUID]int) error {
	rows, err := q.Query(ctx, cellsSQL, ws)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var c authz.Cell
		var role uuid.UUID
		var scope *uuid.UUID
		var cond []byte
		if err := rows.Scan(&c.ID, &role, &c.Atom, &c.Effect, &cond, &c.ScopeType, &scope, &c.OrphanedAt); err != nil {
			return err
		}
		if scope != nil {
			c.ScopeID = *scope
		}
		if c.Conds, err = parseCond(cond); err != nil {
			return fmt.Errorf("cell %s: %w", c.ID, err)
		}
		i, ok := idx[role]
		if !ok {
			continue
		}
		s.Roles[i].Cells = append(s.Roles[i].Cells, c)
	}
	return rows.Err()
}

// parseCond reads {"v":1,"all":[{"op":...,"values":[...]}]} (01 3.17.1); NULL is unconditional. An op the engine does not know is passed on:
// it evaluates as unknown, which denies an allow and applies a deny.
func parseCond(raw []byte) ([]authz.Cond, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	var d struct {
		All []struct {
			Op     string   `json:"op"`
			Values []string `json:"values"`
		} `json:"all"`
	}
	if err := json.Unmarshal(raw, &d); err != nil {
		return nil, ErrBadCondition
	}
	out := make([]authz.Cond, len(d.All))
	for i, t := range d.All {
		out[i] = authz.Cond{Op: t.Op, Values: t.Values}
	}
	return out, nil
}

func (l *Loader) readTeams(ctx context.Context, q db.Querier, ws uuid.UUID, s *authz.WorkspaceSnapshot) error {
	rows, err := q.Query(ctx, teamsSQL, ws)
	if err != nil {
		return err
	}
	for rows.Next() {
		var id uuid.UUID
		var anc *uuid.UUID
		if err := rows.Scan(&id, &anc); err != nil {
			rows.Close()
			return err
		}
		n := s.Teams[id]
		if anc != nil {
			n.Ancestors = append(n.Ancestors, *anc)
		}
		s.Teams[id] = n
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	return l.readInherit(ctx, q, ws, s)
}

func (l *Loader) readInherit(ctx context.Context, q db.Querier, ws uuid.UUID, s *authz.WorkspaceSnapshot) error {
	if l.cfg.Settings == nil {
		return nil
	}
	for id, n := range s.Teams {
		r, err := l.cfg.Settings.Resolve(ctx, q, ws, InheritSetting, settings.Context{TeamID: id})
		if err != nil {
			return err
		}
		var on bool
		if json.Unmarshal(r.Value, &on) == nil {
			n.InheritAccess = on
			s.Teams[id] = n
		}
	}
	return nil
}
