package authzcache

import (
	"slices"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/authz"
)

// Draft is the what-if overlay of explain (F02-16): roles replaced or added by ID, roles removed by ID. The matrix document type of F02-12
// converts into it. It carries cells only; assignments and members stay as loaded.
type Draft struct {
	Upsert []authz.Role
	Delete []uuid.UUID
}

// WithDraft returns a copy of s with the draft applied. s is never modified and the result is never cached, so a draft cannot reach another request.
func WithDraft(s *authz.WorkspaceSnapshot, d Draft) *authz.WorkspaceSnapshot {
	c := cloneWorkspace(s)
	up := map[uuid.UUID]authz.Role{}
	for _, r := range d.Upsert {
		up[r.ID] = cloneRole(r)
	}
	used := map[uuid.UUID]bool{}
	roles := c.Roles[:0]
	for _, r := range c.Roles {
		if slices.Contains(d.Delete, r.ID) {
			continue
		}
		if n, ok := up[r.ID]; ok {
			r, used[r.ID] = n, true
		}
		roles = append(roles, r)
	}
	for _, r := range d.Upsert {
		if n := up[r.ID]; !used[r.ID] && !slices.Contains(d.Delete, r.ID) {
			roles, used[r.ID] = append(roles, n), true
		}
	}
	c.Roles = roles
	return c
}

func cloneWorkspace(s *authz.WorkspaceSnapshot) *authz.WorkspaceSnapshot {
	c := *s
	c.Roles = make([]authz.Role, len(s.Roles))
	for i, r := range s.Roles {
		c.Roles[i] = cloneRole(r)
	}
	c.Teams = make(map[uuid.UUID]authz.TeamNode, len(s.Teams))
	for id, t := range s.Teams {
		t.Ancestors = append([]uuid.UUID(nil), t.Ancestors...)
		c.Teams[id] = t
	}
	c.Edges = make([]authz.TransitionEdge, len(s.Edges))
	for i, e := range s.Edges {
		e.Subjects = append([]authz.Subject(nil), e.Subjects...)
		c.Edges[i] = e
	}
	return &c
}

func cloneRole(r authz.Role) authz.Role {
	cells := make([]authz.Cell, len(r.Cells))
	for i, k := range r.Cells {
		k.OrphanedAt = copyTime(k.OrphanedAt)
		conds := make([]authz.Cond, len(k.Conds))
		for j, x := range k.Conds {
			conds[j] = authz.Cond{Op: x.Op, Values: append([]string(nil), x.Values...)}
		}
		k.Conds, cells[i] = conds, k
	}
	r.Cells = cells
	return r
}
