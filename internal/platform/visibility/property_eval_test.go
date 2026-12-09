package visibility

import (
	"slices"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/authz"
)

func in(ids []uuid.UUID, x uuid.UUID) bool { return x != uuid.Nil && slices.Contains(ids, x) }

type tri int

const (
	triNo tri = iota
	triUnknown
	triYes
)

func b2t(b bool) tri {
	if b {
		return triYes
	}
	return triNo
}

// termTri reads a term in SQL's three-valued logic: a NULL direct column (a customer-less row) is unknown.
func (x row) termTri(t authz.Term) tri {
	switch t.Kind {
	case authz.TermAll:
		return triYes
	case authz.TermNone:
		return triNo
	case authz.TermUnset:
		return b2t(x.customer == uuid.Nil)
	}
	one := func(v uuid.UUID) bool { return in(t.IDs, v) }
	switch t.Col {
	case authz.ColTeam:
		return b2t(one(x.team))
	case authz.ColProject:
		return b2t(one(x.project))
	case authz.ColCustomer:
		if x.customer == uuid.Nil && t.Kind == authz.TermIs {
			return triUnknown
		}
		return b2t(one(x.customer))
	case authz.ColCreatedBy:
		return b2t(one(x.createdBy))
	case authz.ColIssueType:
		return b2t(one(x.issueType))
	case authz.ColAssignee:
		return b2t(slices.ContainsFunc(x.assignees, one))
	case authz.ColLabel:
		return b2t(slices.ContainsFunc(x.labels, one))
	case authz.ColStatusCat:
		return b2t(slices.Contains(t.Strs, x.status))
	}
	return triNo
}

func and3(g []authz.Term, x row) tri {
	out := triYes
	for _, t := range g {
		out = min(out, x.termTri(t))
	}
	return out
}

func or3(gs [][]authz.Term, x row) tri {
	out := triNo
	for _, g := range gs {
		out = max(out, and3(g, x))
	}
	return out
}

// eval is the reference reading of pred, the same boolean the rendered SQL has: allow side TRUE and deny side FALSE.
func (p pred) eval(x row) bool {
	if p.none {
		return false
	}
	return or3(p.allow, x) == triYes && (len(p.deny) == 0 || or3(p.deny, x) == triNo)
}
