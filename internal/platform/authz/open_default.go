package authz

import "github.com/google/uuid"

// openDefault is step 10 (internal members only) and the final deny of step 11.
func (r *run) openDefault() (Decision, error) {
	noGrant := func() (Decision, error) { r.step("11.no_grant"); return r.deny("no_grant"), nil }
	if r.as.MemberType != "internal" || r.ref.field == "*" {
		return noGrant()
	}
	switch r.ref.fam {
	case famFieldView, famFieldEdit:
		coarse := "issue.read"
		if r.ref.fam == famFieldEdit {
			coarse = "issue.update"
		}
		if ok, err := r.holds(coarse); err != nil || !ok || r.closed() {
			if err != nil {
				return Decision{}, err
			}
			return noGrant()
		}
	case famTransition:
		if ok, err := r.holds("issue.transition"); err != nil || !ok {
			if err != nil {
				return Decision{}, err
			}
			return noGrant()
		}
		return r.transitionACL()
	default:
		return noGrant()
	}
	r.step("10.open_default")
	return Decision{Allow: true, Reason: "ok", Matched: []Match{{Source: "open_default"}}}, nil
}

func (r *run) holds(coarse string) (bool, error) {
	a := r.actor
	a.ViewAsID = uuid.Nil // the outer resolution applies the view-as rules once
	d, err := r.sub(a, coarse, r.res)
	return d.Allow, err
}

// closed: some role holds an allow on this exact field atom whose scope matches the resource, so only holders of such an allow pass.
func (r *run) closed() bool {
	for _, c := range r.ws.closed[r.atom] {
		if r.scopeMatch(c.ScopeType, c.ScopeID) != triNo {
			return true
		}
	}
	return false
}

func (r *run) edge() (TransitionEdge, bool) {
	f, t := r.ref.from, r.ref.to
	for _, want := range [][2]uuid.UUID{{f, t}, {f, uuid.Nil}, {uuid.Nil, t}, {uuid.Nil, uuid.Nil}} {
		for _, e := range r.ws.edges {
			if e.From == want[0] && e.To == want[1] {
				return e, true
			}
		}
	}
	return TransitionEdge{}, false
}

func (r *run) subjectHeld(s Subject) bool {
	switch s.Kind {
	case "member_type":
		return s.Value == r.as.MemberType
	case "group":
		for _, g := range r.as.GroupIDs {
			if g == s.ID {
				return true
			}
		}
	case "role":
		for _, g := range r.collect() {
			if g.a.RoleID == s.ID && r.scopeMatch(g.a.ScopeType, g.a.ScopeID) == triYes {
				return true
			}
		}
	}
	return false
}

// transitionACL: effective = NOT(any matching deny subject) AND (everyone OR any matching allow subject); the most specific edge wins.
func (r *run) transitionACL() (Decision, error) {
	r.step("10.open_default")
	e, ok := r.edge()
	allowed := !ok || !e.Restricted
	for _, s := range e.Subjects {
		if !r.subjectHeld(s) {
			continue
		}
		if s.Effect == "deny" {
			return Decision{Reason: "explicit_deny", Matched: []Match{{Source: "workflow_transition_acl"}}}, nil
		}
		allowed = allowed || s.Effect == "allow"
	}
	if !allowed {
		r.step("11.no_grant")
		return r.deny("no_grant"), nil
	}
	return Decision{Allow: true, Reason: "ok", Matched: []Match{{Source: "workflow_transition_acl"}}}, nil
}
