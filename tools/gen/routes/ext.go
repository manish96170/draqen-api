package main

import (
	"fmt"
	"sort"
	"strings"

	"github.com/manish96170/draqen-api/internal/platform/router"
)

func oneOf(v string, allowed ...string) bool {
	for _, a := range allowed {
		if v == a {
			return true
		}
	}
	return false
}

func str(op map[string]any, key string) (string, bool) {
	v, ok := op[key]
	if !ok || v == nil {
		return "", ok
	}
	s, isStr := v.(string)
	return s, isStr
}

func boolean(op map[string]any, key string, loc string, p *Problems) bool {
	v, ok := op[key]
	if !ok {
		return false
	}
	b, isBool := v.(bool)
	if !isBool {
		p.errf(loc, "%s must be a boolean", key)
	}
	return b
}

func enum(op map[string]any, key, loc string, p *Problems, allowed ...string) string {
	v, ok := op[key]
	if !ok {
		return ""
	}
	s, isStr := v.(string)
	if !isStr || !oneOf(s, allowed...) {
		p.errf(loc, "%s must be one of %s", key, strings.Join(allowed, "|"))
		return ""
	}
	return s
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
		out = []string{t}
	case []any:
		for _, e := range t {
			s, ok := e.(string)
			if !ok || s == "" {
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

func cost(op map[string]any, loc string, p *Problems) router.CostSpec {
	var c router.CostSpec
	var err error
	if v, ok := op["x-cost"]; ok {
		c, err = parseCost(v)
	} else if v, ok := op["x-rate-cost"]; ok {
		p.warnf(loc, "x-rate-cost is an alias, use x-cost")
		c, err = parseRateCost(v)
	}
	if err != nil {
		p.errf(loc, "%v", err)
	}
	return c
}

func entitlement(op map[string]any, loc string, p *Problems) string {
	s, ok := str(op, "x-entitlement")
	if !ok {
		p.errf(loc, "x-entitlement must be a key or null")
	}
	if s == "none" {
		return ""
	}
	return s
}

func deprecated(op map[string]any, m *Meta, loc string, p *Problems) {
	v, ok := op["x-draqen-deprecated"]
	if !ok {
		return
	}
	d, isMap := v.(map[string]any)
	if !isMap {
		p.errf(loc, "x-draqen-deprecated must be {since, sunset, replacement}")
		return
	}
	m.DeprecatedSince, _ = d["since"].(string)
	m.DeprecatedSunset, _ = d["sunset"].(string)
	m.DeprecatedReplacement, _ = d["replacement"].(string)
	if m.DeprecatedSince == "" {
		p.errf(loc, "x-draqen-deprecated.since is required")
	}
}

func visibility(op map[string]any, m *Meta, loc string, p *Problems) {
	v, ok := op["x-visibility"]
	if !ok {
		return
	}
	d, isMap := v.(map[string]any)
	if !isMap {
		p.errf(loc, "x-visibility must be {entity, atom}")
		return
	}
	m.VisibilityEntity, _ = d["entity"].(string)
	m.VisibilityAtom, _ = d["atom"].(string)
	if m.VisibilityEntity == "" || m.VisibilityAtom == "" {
		p.errf(loc, "x-visibility needs entity and atom")
	}
}

func unknownExt(op map[string]any, loc string, p *Problems) {
	for k := range op {
		if strings.HasPrefix(k, "x-") && !knownExt[k] {
			p.warnf(loc, "unknown extension %s ignored", k)
		}
	}
}

func opLoc(file, method, path string) string {
	return fmt.Sprintf("%s: %s %s", file, strings.ToUpper(method), path)
}
