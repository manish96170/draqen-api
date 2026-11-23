package authz

import (
	"slices"

	"github.com/google/uuid"
)

type group []Term

func (r *run) teamSet(id uuid.UUID) []uuid.UUID {
	out := []uuid.UUID{id}
	for t, n := range r.ws.teams {
		if n.InheritAccess && slices.Contains(n.Ancestors, id) {
			out = append(out, t)
		}
	}
	slices.SortFunc(out, func(a, b uuid.UUID) int { return slices.Compare(a[:], b[:]) })
	return out
}

// scopeTerms: the row predicate of one scope; ok is false when the scope can never match (an unknown scope type matches every row for a
// deny, as in Can).
func (r *run) scopeTerms(typ string, id uuid.UUID, deny bool) ([]Term, bool) {
	in := func(c LogicalCol, ids ...uuid.UUID) ([]Term, bool) {
		return []Term{{Kind: TermIn, Col: c, IDs: ids}}, id != uuid.Nil
	}
	switch typ {
	case "workspace":
		return nil, true
	case "team":
		return in(ColTeam, r.teamSet(id)...)
	case "project":
		return in(ColProject, id)
	case "issue_type":
		return in(ColIssueType, id)
	case "label":
		return in(ColLabel, id)
	case "customer":
		if r.as.CustomerID == id && id != uuid.Nil {
			return nil, true
		}
		return in(ColCustomer, id)
	}
	return nil, deny
}

// condGroups ANDs the conditions onto every alternative; own_only (creator OR assignee) doubles the alternatives.
func (r *run) condGroups(alts []group, conds []Cond, deny bool) []group {
	u, cu := r.actor.UserID, r.as.CustomerID
	for _, k := range conds {
		var next []group
		for _, a := range alts {
			switch k.Op {
			case "own_only":
				next = append(next, append(slices.Clone(a), Term{Kind: TermIs, Col: ColCreatedBy, IDs: []uuid.UUID{u}}),
					append(slices.Clone(a), Term{Kind: TermIs, Col: ColAssignee, IDs: []uuid.UUID{u}}))
			case "same_customer":
				if cu != uuid.Nil {
					next = append(next, append(slices.Clone(a), Term{Kind: TermIs, Col: ColCustomer, IDs: []uuid.UUID{cu}}))
				} else if deny {
					next = append(next, a)
				}
			case "status_category_in":
				next = append(next, append(slices.Clone(a), Term{Kind: TermIn, Col: ColStatusCat, Strs: slices.Clone(k.Values)}))
			default:
				if deny {
					next = append(next, a)
				}
			}
		}
		alts = next
	}
	return alts
}

// groups compiles steps 6 to 9 in Plan mode: D (deny cells) and P (allow cells) as lists of ANDed term groups.
func (r *run) groups() (allow, deny []group) {
	for _, g := range r.collect() {
		for _, c := range g.role.byAtom[r.atom] {
			isDeny := c.Effect == "deny"
			at, ok := r.scopeTerms(g.a.ScopeType, g.a.ScopeID, isDeny)
			if !ok {
				continue
			}
			if (isDeny && g.role.protected && r.info.Protected) || (!isDeny && !g.allowOK) {
				continue
			}
			ct, ok := r.scopeTerms(c.ScopeType, c.ScopeID, isDeny)
			if !ok || (c.Effect != "allow" && !isDeny) {
				continue
			}
			base := group(append(slices.Clone(at), ct...))
			for _, a := range r.condGroups([]group{base}, c.Conds, isDeny) {
				if isDeny {
					deny = append(deny, a)
				} else {
					allow = append(allow, a)
				}
			}
		}
	}
	return allow, deny
}

func (r *run) compile() (*plan, error) {
	if r.info.SettingGate != "" {
		return denyAllPlan(), nil
	}
	d, stop, err := r.gates()
	if err != nil {
		return nil, err
	}
	if !stop {
		d, stop = r.ceiling()
	}
	if !stop {
		d, stop = r.credential()
	}
	if stop && !d.Allow {
		return denyAllPlan(), nil
	}
	var p *plan
	if r.info.Baseline && len(r.actor.Credential.TeamRestriction) == 0 {
		p = allowAllPlan()
	} else {
		allow, deny := r.groups()
		if r.info.Baseline {
			allow, deny = []group{nil}, nil
		}
		if tr := r.actor.Credential.TeamRestriction; len(tr) > 0 {
			for i := range allow {
				allow[i] = append(allow[i], Term{Kind: TermIn, Col: ColTeam, IDs: slices.Clone(tr)})
			}
		}
		p = assemble(allow, deny)
	}
	if r.actor.ViewAsID != uuid.Nil && !p.denyAll {
		return r.viewAsPlan(p)
	}
	return p, nil
}
