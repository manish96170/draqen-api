package authz

func (r *run) candidates() []string {
	if (r.ref.fam == famFieldView || r.ref.fam == famFieldEdit) && r.ref.field != "*" {
		return []string{r.atom, "field.*." + r.atom[len(r.atom)-4:]}
	}
	return []string{r.atom}
}

func chain(a Assignment, c Cell) []string {
	return []string{"assignment:" + a.ScopeType + ":" + a.ScopeID.String(), "cell:" + c.ScopeType + ":" + c.ScopeID.String()}
}

// grants runs steps 6 to 11: collect, scope match, deny wins, allow, open-by-default, otherwise deny.
func (r *run) grants() (Decision, error) {
	r.step("6.collect")
	r.step("7.scope_match")
	var denies, allows []Match
	for _, g := range r.collect() {
		if r.ref.fam == famTransition {
			break // 01 3.17: role_permissions never hold transition atoms; the workflow ACL is the only source
		}
		am := r.scopeMatch(g.a.ScopeType, g.a.ScopeID)
		if am == triNo {
			continue
		}
		for _, cand := range r.candidates() {
			for _, c := range g.role.byAtom[cand] {
				m := r.cellMatch(am, c)
				mt := Match{AssignmentID: g.a.ID, RoleID: g.a.RoleID, CellID: c.ID, ScopeChain: chain(g.a, c), Source: g.a.Source}
				switch {
				case c.Effect == "deny" && (!g.role.protected || !r.info.Protected) && m != triNo:
					denies = append(denies, mt)
				case c.Effect == "allow" && g.allowOK && m == triYes:
					allows = append(allows, mt)
				}
			}
		}
	}
	if len(denies) > 0 {
		r.step("8.deny_wins")
		return Decision{Reason: "explicit_deny", Matched: denies}, nil
	}
	if len(allows) > 0 {
		r.step("9.allow")
		return Decision{Allow: true, Reason: "ok", Matched: allows}, nil
	}
	return r.openDefault()
}
