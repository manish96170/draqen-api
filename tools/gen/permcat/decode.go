package main

import (
	"encoding/json"
	"regexp"
)

var grantRe = regexp.MustCompile(`^(A\*?|-|·|O|D|N/A|C:[ock]{1,3})$`)

func get[T any](file string, r record, k string, req bool) (v T, err error) {
	f, ok := r.fields[k]
	if !ok {
		if req {
			return v, &parseError{file, r.line, "atom record is missing column " + k}
		}
		return v, nil
	}
	if err := json.Unmarshal([]byte(f.raw), &v); err != nil {
		return v, &parseError{file, f.line, "column " + k + " has an unexpected format: " + f.raw}
	}
	return v, nil
}

func oneOf(file string, r record, k string, vals []string, set map[string]bool) error {
	for _, v := range vals {
		if !set[v] {
			return &parseError{file, r.fields[k].line, "column " + k + " has unknown value " + v}
		}
	}
	return nil
}

func decodeAtom(file string, r record) (a Atom, err error) {
	a.Line = r.line
	strs := []struct {
		k   string
		dst *string
		req bool
	}{{"id", &a.ID, true}, {"group", &a.Group, true}, {"plan", &a.Plan, true}, {"audit", &a.Audit, true},
		{"setting_gate", &a.SettingGate, false}, {"phase", &a.Phase, false}}
	for _, s := range strs {
		if *s.dst, err = get[string](file, r, s.k, s.req); err != nil {
			return a, err
		}
	}
	lists := []struct {
		k   string
		dst *[]string
	}{{"scopes", &a.Scopes}, {"conds", &a.Conds}, {"member_types", &a.MemberTypes}, {"requires", &a.Requires}}
	for _, l := range lists {
		if *l.dst, err = get[[]string](file, r, l.k, l.k != "requires"); err != nil {
			return a, err
		}
	}
	bools := []struct {
		k   string
		dst *bool
	}{{"baseline", &a.Baseline}, {"instance", &a.Instance}, {"dynamic", &a.Dynamic}}
	for _, b := range bools {
		if *b.dst, err = get[bool](file, r, b.k, false); err != nil {
			return a, err
		}
	}
	if err = oneOf(file, r, "audit", []string{a.Audit}, auditVals); err != nil {
		return a, err
	}
	if err = oneOf(file, r, "scopes", a.Scopes, scopeVals); err != nil {
		return a, err
	}
	if err = oneOf(file, r, "member_types", a.MemberTypes, memberVals); err != nil {
		return a, err
	}
	return a, decodeGrants(file, r, &a)
}

func decodeGrants(file string, r record, a *Atom) error {
	g, err := get[map[string]string](file, r, "grants", false)
	if err != nil {
		return err
	}
	for k := range g {
		found := false
		for _, role := range Roles {
			found = found || role == k
		}
		if !found {
			return &parseError{file, r.fields["grants"].line, "grants has unknown role " + k}
		}
	}
	for k, v := range g {
		if !grantRe.MatchString(v) {
			return &parseError{file, r.fields["grants"].line, "grants has unknown value " + v + " for role " + k}
		}
	}
	for i, role := range Roles {
		a.Grants[i] = g[role]
	}
	return nil
}
