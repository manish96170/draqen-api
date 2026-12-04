package settings

import (
	"bytes"
	"context"
	"encoding/json"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

const (
	ScopeDefault   = "default"
	ScopeWorkspace = "workspace"
	ScopeTeam      = "team"
	ScopeProject   = "project"
	ScopeRole      = "role"
	ScopeUser      = "user"
)

func first(rows []row, scope string, id uuid.UUID) (row, bool) {
	for _, r := range rows {
		if r.scope == scope && r.id == id {
			return r, true
		}
	}
	return row{}, false
}

// toggle is the child team's own row of team.inherit.<group> (resolved without inheritance); a missing row is the registry default, true when the
// toggle key itself is not registered (D-wfc-6).
func (e *Engine) toggle(m *wsMap, group string, team uuid.UUID) bool {
	k := Key("team.inherit." + group)
	if r, ok := first(m.rows[k], ScopeTeam, team); ok {
		var b bool
		return json.Unmarshal(r.value, &b) == nil && b
	}
	if d, ok := e.reg.Def(k); ok {
		var b bool
		return json.Unmarshal(d.Default, &b) != nil || b
	}
	return true
}

// teams lists the teams whose rows count, broad to narrow: the context team and, while each team's own toggle allows it, its ancestors. A key with
// no inherit_group is not inherited from the parent team (03 3.29).
func (e *Engine) teamList(ctx context.Context, q db.Querier, ws uuid.UUID, def *Def, m *wsMap, team uuid.UUID) ([]uuid.UUID, error) {
	if def.InheritGroup == "" || e.teams == nil {
		return []uuid.UUID{team}, nil
	}
	anc, err := e.teams.Ancestors(ctx, q, ws, team)
	if err != nil {
		return nil, err
	}
	out, cur := []uuid.UUID{team}, team
	for i := len(anc) - 1; i >= 0 && e.toggle(m, def.InheritGroup, cur); i-- {
		out, cur = append([]uuid.UUID{anc[i]}, out...), anc[i]
	}
	return out, nil
}

// chain is workspace, the first of the context roles that has a row (RoleIDs are ordered highest precedence first), the team rows, the user row.
func (e *Engine) chain(ctx context.Context, q db.Querier, ws uuid.UUID, def *Def, m *wsMap, c Context, store bool) ([]row, error) {
	rows := m.rows[def.Key]
	var out []row
	if r, ok := first(rows, ScopeWorkspace, ws); ok {
		out = append(out, r)
	}
	if in(ScopeRole, def.Scopes) {
		for _, id := range c.RoleIDs {
			if r, ok := first(rows, ScopeRole, id); ok {
				out = append(out, r)
				break
			}
		}
	}
	if in(ScopeTeam, def.Scopes) && c.TeamID != uuid.Nil {
		ts, err := e.teamList(ctx, q, ws, def, m, c.TeamID)
		if err != nil {
			return nil, err
		}
		for _, t := range ts {
			if r, ok := first(rows, ScopeTeam, t); ok {
				out = append(out, r)
			}
		}
	}
	if in(ScopeUser, def.Scopes) && c.UserID != uuid.Nil {
		u, err := e.userRows(ctx, q, ws, c.UserID, m, store)
		if err != nil {
			return nil, err
		}
		if r, ok := first(u[def.Key], ScopeUser, c.UserID); ok {
			out = append(out, r)
		}
	}
	return out, nil
}

func (e *Engine) resolveIn(ctx context.Context, q db.Querier, ws uuid.UUID, def *Def, m *wsMap, c Context, store bool) (Resolved, error) {
	rows, err := e.chain(ctx, q, ws, def, m, c, store)
	if err != nil {
		return Resolved{}, err
	}
	return walk(def, rows), nil
}

// walk is the 03 4.3 loop: broad to narrow, an earlier lock stops it, the instance cap clamps the result.
func walk(def *Def, rows []row) Resolved {
	val, src := def.Default, Source{Scope: ScopeDefault}
	res := Resolved{Key: def.Key, Default: bytes.Clone(def.Default)}
	for _, r := range rows {
		if res.LockedAt != nil {
			break
		}
		res.Inherited = &Inherited{From: src, Value: bytes.Clone(val)}
		val, src, res.Locked = r.value, Source{Scope: r.scope, ID: r.id}, r.locked && def.Lockable
		if res.Locked {
			at := src
			res.LockedAt = &at
		}
	}
	res.Value, res.Source = bytes.Clone(val), src
	if len(def.InstanceMax) > 0 {
		if c, err := parseCap(def.InstanceMax); err == nil {
			res.Value, _ = c.clamp(res.Value)
		}
	}
	return res
}
