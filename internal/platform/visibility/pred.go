package visibility

import (
	"errors"
	"slices"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/authz"
)

// ErrBadPlan: the term list of a plan is inconsistent (a group mixes signs); the composer refuses it instead of guessing.
var ErrBadPlan = errors.New("visibility: inconsistent plan terms")

// pred is the L3 of 01 4.4: NOT (OR of deny groups) AND (OR of allow groups), each group an AND of terms. none is FALSE.
type pred struct {
	allow, deny [][]authz.Term
	none        bool
}

func (p pred) allowAll() bool {
	return !p.none && len(p.deny) == 0 && len(p.allow) == 1 && len(p.allow[0]) == 0
}

func strsCol(c authz.LogicalCol) bool { return c == authz.ColStatusCat || c == authz.ColVisibility }

// expressible is the allow-list of (kind, column) pairs the composer can render; everything else fails closed.
func expressible(t authz.Term, spec Spec) bool {
	if _, ok := spec.Cols[t.Col]; !ok {
		return false
	}
	switch t.Kind {
	case authz.TermIn:
		if strsCol(t.Col) {
			return len(t.Strs) > 0 && len(t.IDs) == 0
		}
		return len(t.Strs) == 0
	case authz.TermUnset:
		return t.Col == authz.ColCustomer && len(t.IDs) == 0 && len(t.Strs) == 0
	case authz.TermIs:
		if strsCol(t.Col) {
			return len(t.Strs) == 1 && len(t.IDs) == 0
		}
		return len(t.IDs) == 1 && t.IDs[0] != uuid.Nil && len(t.Strs) == 0
	}
	return false
}

// buildPred groups the terms and simplifies them under the pinned team. A term that cannot be expressed or is false under the pin makes
// an allow group FALSE (dropped) and a deny group weaker by that term (kept, so it denies at least as much): fail closed both ways.
func buildPred(terms []authz.Term, spec Spec, pin uuid.UUID) (pred, error) {
	var order []int
	by := map[int][]authz.Term{}
	neg := map[int]bool{}
	for _, t := range terms {
		g, seen := by[t.Group]
		if !seen {
			order = append(order, t.Group)
			neg[t.Group] = t.Negated
		} else if neg[t.Group] != t.Negated {
			return pred{}, ErrBadPlan
		}
		by[t.Group] = append(g, t)
	}
	var p pred
	for _, gi := range order {
		var keep []authz.Term
		dead := false
		for _, t := range by[gi] {
			switch {
			case t.Kind == authz.TermAll:
			case t.Kind == authz.TermNone:
				dead = true
			case pin != uuid.Nil && t.Col == authz.ColTeam && t.Kind == authz.TermIn && expressible(t, spec):
				dead = dead || !slices.Contains(t.IDs, pin)
			case !expressible(t, spec):
				if !neg[gi] {
					dead = true
				}
			default:
				keep = append(keep, t)
			}
		}
		switch {
		case dead:
		case neg[gi]:
			p.deny = append(p.deny, keep)
		default:
			p.allow = append(p.allow, keep)
		}
	}
	return p.normalize(), nil
}

// normalize applies the closing rules of 01 4.4: no allow group or an unconditional deny group is FALSE, and an unconditional allow
// group collapses the allow side to TRUE.
func (p pred) normalize() pred {
	if len(p.allow) == 0 || slices.ContainsFunc(p.deny, func(g []authz.Term) bool { return len(g) == 0 }) {
		return pred{none: true}
	}
	if slices.ContainsFunc(p.allow, func(g []authz.Term) bool { return len(g) == 0 }) {
		p.allow = [][]authz.Term{nil}
	}
	return p
}

// assume drops what the rendered L1 clause "team IN eff" already proves: a team term whose set contains eff is true, one that does not
// meet eff is false (its group disappears). Only valid when the canonical L1 provider renders that clause.
func (p pred) assume(eff []uuid.UUID) pred {
	cut := func(gs [][]authz.Term) (out [][]authz.Term) {
	next:
		for _, g := range gs {
			var keep []authz.Term
			for _, t := range g {
				if t.Kind == authz.TermIn && t.Col == authz.ColTeam {
					switch {
					case len(intersect(eff, t.IDs)) == 0:
						continue next
					case len(intersect(eff, t.IDs)) == len(eff):
						continue
					}
				}
				keep = append(keep, t)
			}
			out = append(out, keep)
		}
		return out
	}
	return pred{allow: cut(p.allow), deny: cut(p.deny)}.normalize()
}

// teamUnion is the union over the allow groups of the team set each group is limited to; restricted is false when any allow group is
// not limited to teams (so L1 alone bounds the rows).
func (p pred) teamUnion() (ids []uuid.UUID, restricted bool) {
	for _, g := range p.allow {
		var set []uuid.UUID
		found := false
		for _, t := range g {
			if t.Kind != authz.TermIn || t.Col != authz.ColTeam {
				continue
			}
			if !found {
				set, found = slices.Clone(t.IDs), true
			} else {
				set = intersect(set, t.IDs)
			}
		}
		if !found {
			return nil, false
		}
		ids = append(ids, set...)
	}
	return ids, true
}

func intersect(a, b []uuid.UUID) []uuid.UUID {
	var out []uuid.UUID
	for _, x := range a {
		if slices.Contains(b, x) && !slices.Contains(out, x) {
			out = append(out, x)
		}
	}
	return out
}
