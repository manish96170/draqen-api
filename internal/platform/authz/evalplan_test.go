package authz_test

import (
	"slices"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/authz"
)

type row struct {
	team, project, itype, customer, creator uuid.UUID
	labels, assignees                       []uuid.UUID
	cat                                     string
}

func (r row) scope() authz.Scope {
	return authz.Scope{TeamID: r.team, ProjectID: r.project, IssueTypeID: r.itype, CustomerID: r.customer, LabelIDs: r.labels,
		Attrs: authz.Attrs{CreatorID: r.creator, AssigneeIDs: r.assignees, StatusCategory: r.cat}}
}

func (r row) holds(t authz.Term) bool {
	has := func(v uuid.UUID) bool { return slices.Contains(t.IDs, v) }
	switch t.Kind {
	case authz.TermAll:
		return true
	case authz.TermNone:
		return false
	case authz.TermUnset:
		return t.Col == authz.ColCustomer && r.customer == uuid.Nil
	}
	switch t.Col {
	case authz.ColTeam:
		return has(r.team)
	case authz.ColProject:
		return has(r.project)
	case authz.ColIssueType:
		return has(r.itype)
	case authz.ColCustomer:
		return has(r.customer)
	case authz.ColCreatedBy:
		return has(r.creator)
	case authz.ColAssignee:
		return slices.ContainsFunc(r.assignees, has)
	case authz.ColLabel:
		return slices.ContainsFunc(r.labels, has)
	case authz.ColStatusCat:
		return slices.Contains(t.Strs, r.cat)
	}
	return false
}

// evalPlan is L3 of 01 4.4: NOT(OR of negated groups) AND (OR of the other groups); terms of one group are ANDed.
func evalPlan(p authz.Plan, r row) bool {
	groups := map[int]bool{}
	neg := map[int]bool{}
	for _, t := range p.Terms() {
		if _, ok := groups[t.Group]; !ok {
			groups[t.Group] = true
		}
		neg[t.Group] = t.Negated
		groups[t.Group] = groups[t.Group] && r.holds(t)
	}
	allowed := false
	for g, v := range groups {
		if neg[g] && v {
			return false
		}
		if !neg[g] && v {
			allowed = true
		}
	}
	return allowed
}
