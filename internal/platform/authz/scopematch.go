package authz

import (
	"slices"

	"github.com/google/uuid"
)

// tri is a three-valued match: unknown means "cannot be evaluated", which counts as true for a deny and false for an allow.
type tri int8

const (
	triNo tri = iota
	triYes
	triUnknown
)

func and(a, b tri) tri {
	if a == triNo || b == triNo {
		return triNo
	}
	if a == triUnknown || b == triUnknown {
		return triUnknown
	}
	return triYes
}

func yesNo(b bool) tri {
	if b {
		return triYes
	}
	return triNo
}

// scopeMatch is step 7 for one scope (of an assignment or of a cell).
func (r *run) scopeMatch(typ string, id uuid.UUID) tri {
	res := r.res
	switch typ {
	case "workspace":
		return triYes
	case "team":
		t := res.TeamID
		if t == uuid.Nil || id == uuid.Nil {
			return triNo
		}
		if t == id {
			return triYes
		}
		n, ok := r.ws.teams[t]
		return yesNo(ok && n.InheritAccess && slices.Contains(n.Ancestors, id))
	case "project":
		return yesNo(id != uuid.Nil && res.ProjectID == id)
	case "issue_type":
		return yesNo(id != uuid.Nil && res.IssueTypeID == id)
	case "customer":
		return yesNo(id != uuid.Nil && (res.CustomerID == id || r.as.CustomerID == id))
	case "label":
		return yesNo(id != uuid.Nil && slices.Contains(res.LabelIDs, id))
	}
	return triUnknown
}

func (r *run) customerOf() uuid.UUID {
	if r.res.CustomerID != uuid.Nil {
		return r.res.CustomerID
	}
	return r.res.Attrs.CustomerID
}

func (r *run) condMatch(c Cond) tri {
	at := r.res.Attrs
	switch c.Op {
	case "own_only":
		u := r.actor.UserID
		if u != uuid.Nil && (at.CreatorID == u || slices.Contains(at.AssigneeIDs, u)) {
			return triYes
		}
		if at.CreatorID != uuid.Nil && len(at.AssigneeIDs) > 0 {
			return triNo
		}
		return triUnknown
	case "same_customer":
		cu := r.customerOf()
		if cu == uuid.Nil {
			return triUnknown
		}
		return yesNo(r.as.CustomerID != uuid.Nil && cu == r.as.CustomerID)
	case "status_category_in":
		if at.StatusCategory == "" {
			return triUnknown
		}
		return yesNo(slices.Contains(c.Values, at.StatusCategory))
	}
	return triUnknown
}

// cellMatch combines the assignment scope, the cell scope and every condition (all ANDed).
func (r *run) cellMatch(assignment tri, c Cell) tri {
	m := and(assignment, r.scopeMatch(c.ScopeType, c.ScopeID))
	for _, k := range c.Conds {
		m = and(m, r.condMatch(k))
	}
	return m
}
