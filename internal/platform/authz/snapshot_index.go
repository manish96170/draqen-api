package authz

import (
	"fmt"
	"strings"

	"github.com/google/uuid"
)

const maxBaseDepth = 4

type roleIdx struct {
	memberType string
	protected  bool
	byAtom     map[string][]Cell
}

// wsIndex is the immutable, engine-owned form of a WorkspaceSnapshot (copies only, so a loader mutating its snapshot later changes nothing).
type wsIndex struct {
	status string
	roles  map[uuid.UUID]*roleIdx
	teams  map[uuid.UUID]TeamNode
	edges  []TransitionEdge
	closed map[string][]Cell // allow cells per exact field atom, any role: the closed-field set of 01 4.2 step 10
}

func condKey(c Cell) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s|%s|%s", c.Atom, c.ScopeType, c.ScopeID)
	for _, k := range c.Conds {
		fmt.Fprintf(&b, "|%s:%s", k.Op, strings.Join(k.Values, ","))
	}
	return b.String()
}

func copyCell(c Cell) Cell {
	d := c
	d.Conds = make([]Cond, len(c.Conds))
	for i, k := range c.Conds {
		d.Conds[i] = Cond{Op: k.Op, Values: append([]string(nil), k.Values...)}
	}
	return d
}

// flatten merges the base chain: a child cell replaces a base cell with the same (atom, scope, condition); the rest is the union.
func flatten(byID map[uuid.UUID]Role, r Role) []Cell {
	var out []Cell
	seen := map[string]bool{}
	visited := map[uuid.UUID]bool{}
	for depth := 0; depth < maxBaseDepth; depth++ {
		if visited[r.ID] {
			break
		}
		visited[r.ID] = true
		own := map[string]bool{}
		for _, c := range r.Cells {
			if c.OrphanedAt != nil {
				continue
			}
			k := condKey(c)
			if seen[k] {
				continue
			}
			own[k] = true
			out = append(out, copyCell(c))
		}
		for k := range own {
			seen[k] = true
		}
		next, ok := byID[r.BaseID]
		if r.BaseID == uuid.Nil || !ok {
			break
		}
		r = next
	}
	return out
}

func buildIndex(s *WorkspaceSnapshot) *wsIndex {
	x := &wsIndex{status: s.Status, roles: map[uuid.UUID]*roleIdx{}, teams: map[uuid.UUID]TeamNode{}, closed: map[string][]Cell{}}
	byID := make(map[uuid.UUID]Role, len(s.Roles))
	for _, r := range s.Roles {
		byID[r.ID] = r
	}
	for _, r := range s.Roles {
		ri := &roleIdx{memberType: r.MemberType, protected: r.Protected, byAtom: map[string][]Cell{}}
		for _, c := range flatten(byID, r) {
			ri.byAtom[c.Atom] = append(ri.byAtom[c.Atom], c)
			if c.Effect == "allow" {
				if ref, ok := parseAtom(c.Atom); ok && (ref.fam == famFieldView || ref.fam == famFieldEdit) && ref.field != "*" {
					x.closed[c.Atom] = append(x.closed[c.Atom], c)
				}
			}
		}
		x.roles[r.ID] = ri
	}
	for id, t := range s.Teams {
		x.teams[id] = TeamNode{Ancestors: append([]uuid.UUID(nil), t.Ancestors...), InheritAccess: t.InheritAccess}
	}
	for _, e := range s.Edges {
		e.Subjects = append([]Subject(nil), e.Subjects...)
		x.edges = append(x.edges, e)
	}
	return x
}
