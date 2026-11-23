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
	if alias, ok := op["x-permission"]; ok {
		p.warnf(loc, "x-permission is an alias, use x-permissions")
		if !has {
			v, has = alias, true
		}
	}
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
