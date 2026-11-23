package authz

import (
	"slices"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

// maxIntersect bounds the view-as cross product; above it the plan fails closed to deny-all.
const maxIntersect = 256

// assemble builds the plan: L3 = NOT(d1 OR d2 ...) AND (p1 OR p2 ...). An empty allow list is deny-all, an unconditional allow collapses
// the allow side to TRUE, and an unconditional deny is deny-all (01 4.4).
func assemble(allow, deny []group) *plan {
	if len(allow) == 0 || slices.ContainsFunc(deny, func(g group) bool { return len(g) == 0 }) {
		return denyAllPlan()
	}
	if i := slices.IndexFunc(allow, func(g group) bool { return len(g) == 0 }); i >= 0 {
		allow = []group{nil}
	}
	p := &plan{clauses: len(allow) + len(deny)}
	n := 0
	emit := func(g group, neg bool) {
		n++
		if len(g) == 0 {
			p.terms = append(p.terms, Term{Kind: TermAll, Group: n, Negated: neg})
		}
		for _, t := range g {
			t.Negated, t.Group = neg, n
			p.terms = append(p.terms, t)
		}
	}
	for _, g := range allow {
		emit(g, false)
	}
	for _, g := range deny {
		emit(g, true)
	}
	p.allowAll = len(deny) == 0 && len(allow) == 1 && len(allow[0]) == 0
	return p
}

func split(p *plan) (allow, deny []group) {
	by := map[int]group{}
	neg := map[int]bool{}
	var order []int
	for _, t := range p.terms {
		if _, ok := by[t.Group]; !ok {
			order = append(order, t.Group)
			by[t.Group] = group{}
		}
		neg[t.Group] = t.Negated
		if _, ok := by[t.Group]; !ok {
			by[t.Group] = group{}
		}
		if t.Kind != TermAll {
			by[t.Group] = append(by[t.Group], t)
		}
	}
	for _, g := range order {
		if neg[g] {
			deny = append(deny, by[g])
		} else {
			allow = append(allow, by[g])
		}
	}
	return allow, deny
}

// viewAsPlan intersects the target's plan with the plan of the admin (Actor.OnBehalfOf), as Can does.
func (r *run) viewAsPlan(p *plan) (*plan, error) {
	admin := r.actor.OnBehalfOf
	if admin == uuid.Nil || admin == r.actor.UserID || r.depth >= 2 {
		return denyAllPlan(), nil
	}
	a := reqctx.Actor{WorkspaceID: r.actor.WorkspaceID, UserID: admin, MemberType: "internal", ActorType: "user", ActorID: admin}
	c := &run{e: r.e, ctx: r.ctx, actor: a, atom: r.atom, info: r.info, ref: r.ref, ti: r.ti, depth: r.depth + 1, planning: true}
	ap, err := c.planFor()
	if err != nil || ap.denyAll {
		return denyAllPlan(), err
	}
	a1, d1 := split(p)
	a2, d2 := split(ap)
	if len(a1)*len(a2) > maxIntersect {
		return denyAllPlan(), nil
	}
	var allow []group
	for _, x := range a1 {
		for _, y := range a2 {
			allow = append(allow, append(slices.Clone(x), y...))
		}
	}
	return assemble(allow, append(d1, d2...)), nil
}
