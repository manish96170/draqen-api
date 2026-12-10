package main

import (
	"sort"
	"strings"
)

// idempotent reads x-idempotent: a boolean or claim-only (reveal-once creates, F19). POST and PATCH default to true.
func idempotent(op map[string]any, method, loc string, p *Problems) (on, claimOnly bool) {
	v, ok := op["x-idempotent"]
	if !ok {
		return method == "POST" || method == "PATCH", false
	}
	switch t := v.(type) {
	case bool:
		return t, false
	case string:
		if t == "claim-only" {
			return true, true
		}
	}
	p.errf(loc, "x-idempotent must be a boolean or claim-only")
	return false, false
}

func permissions(op map[string]any, loc string, p *Problems) ([]string, bool) {
	v, has := op["x-permissions"]
	var out []string
	switch t := v.(type) {
	case nil:
	case string:
		if strings.TrimSpace(t) == "" {
			p.errf(loc, "x-permissions must not be empty")
			break
		}
		out = []string{t}
	case []any:
		for _, e := range t {
			s, ok := e.(string)
			if !ok || strings.TrimSpace(s) == "" {
				p.errf(loc, "x-permissions entries must be non-empty strings")
				continue
			}
			out = append(out, s)
		}
	default:
		p.errf(loc, "x-permissions must be a list of atoms")
	}
	sort.Strings(out)
	return out, has
}

// Special x-permissions values. permNone marks a public operation, permAuthenticated an operation any signed-in
// user may call (no atom). Both stand alone in the list.
const (
	permNone          = "none"
	permAuthenticated = "authenticated"
)

// permissionsMode validates the special values and x-permissions-mode and returns the effective mode:
// "" for fewer than two atoms, otherwise any or all (default all).
func permissionsMode(op map[string]any, perms []string, auth, loc string, p *Problems) string {
	for _, special := range []string{permNone, permAuthenticated} {
		for _, a := range perms {
			if a == special && len(perms) > 1 {
				p.errf(loc, "x-permissions value %q must be the only entry", special)
			}
		}
	}
	if len(perms) == 1 && perms[0] == permNone && auth != "public" {
		p.errf(loc, "x-permissions [none] needs x-auth: public (or security: [])")
	}
	if len(perms) == 1 && perms[0] == permAuthenticated && auth != "bearer" {
		p.errf(loc, "x-permissions [authenticated] needs x-auth: bearer")
	}
	v, ok := op["x-permissions-mode"]
	if !ok {
		if len(perms) >= 2 {
			return "all"
		}
		return ""
	}
	s, isStr := v.(string)
	if !isStr || (s != "any" && s != "all") {
		p.errf(loc, "x-permissions-mode must be one of any|all")
		return ""
	}
	if len(perms) < 2 {
		p.errf(loc, "x-permissions-mode needs 2 or more atoms in x-permissions")
		return ""
	}
	return s
}
