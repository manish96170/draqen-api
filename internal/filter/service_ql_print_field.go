package filter

import (
	"sort"
	"strings"
)

// fieldName is the query name of a field: the registry key, or cf.<key> for a custom field.
func fieldName(fd Field) string {
	if k, ok := customKey(fd.Key); ok {
		return "cf." + k
	}
	return fd.Key
}

// field renders the value object of one registry key: comparators only, one quantifier, nested keys only, or (several kinds of
// member) one `f.with:( ... )` term. An empty object on a relation key is `f:()`.
func (pr printer) field(sc qscope, k string, v any, depth int) ([]string, bool) {
	fd, st := sc.lookup(k)
	obj, isObj := v.(map[string]any)
	if st != lkFound || fd.Key != k || !isObj {
		return nil, false
	}
	if len(obj) == 0 {
		return pr.sub(sc, fd, "", obj, depth)
	}
	var cmps, quants, nested []string
	for op := range obj {
		switch {
		case comparatorOps[op]:
			cmps = append(cmps, op)
		case quantifiers[op]:
			quants = append(quants, op)
		default:
			nested = append(nested, op)
		}
	}
	sort.Strings(cmps)
	sort.Strings(quants)
	switch {
	case len(cmps) > 1 && len(quants)+len(nested) == 0 && pr.withCmp:
		return pr.with(sc, fd, cmps, nil, obj, depth)
	case len(cmps) > 0 && len(quants)+len(nested) == 0:
		return pr.comparators(fd, cmps, obj)
	case len(quants) == 1 && len(cmps)+len(nested) == 0:
		return pr.quant(sc, fd, quants[0], obj[quants[0]], depth)
	case len(nested) > 0 && len(cmps)+len(quants) == 0:
		if t, ok := sugarText(fd, "", obj); ok {
			return []string{t}, true
		}
		return pr.sub(sc, fd, "", obj, depth)
	}
	return pr.with(sc, fd, cmps, quants, obj, depth)
}

func (pr printer) comparators(fd Field, ops []string, obj map[string]any) ([]string, bool) {
	var out []string
	for _, op := range ops {
		t, ok := pr.cmpText(fd, op, obj[op])
		if !ok {
			return nil, false
		}
		out = append(out, t)
	}
	return out, true
}

// quant renders f.every:( ... ), and f.none:( ... ) or the negated sugar -f:v.
func (pr printer) quant(sc qscope, fd Field, q string, inner any, depth int) ([]string, bool) {
	m, ok := inner.(map[string]any)
	if !ok {
		return nil, false
	}
	if q == "none" {
		if t, ok := sugarText(fd, "-", m); ok {
			return []string{t}, true
		}
	}
	return pr.sub(sc, fd, "."+q, m, depth)
}

func (pr printer) sub(sc qscope, fd Field, mod string, m map[string]any, depth int) ([]string, bool) {
	ns, found := sc.nested(fd.Nested)
	if !found || depth+1 > MaxQueryNesting {
		return nil, false
	}
	ts, ok := pr.object(ns, m, depth+1)
	if !ok || len(ts) == 0 && len(m) > 0 {
		return nil, false
	}
	return []string{fieldName(fd) + mod + ":(" + strings.Join(ts, " ") + ")"}, true
}

// sugarText renders the sugar form of a relation filter holding one nested comparator: assignee:alice, status:started,backlog, -label:bug.
// It is only used when relSugar maps every value back to the same nested field; Print verifies the whole text anyway.
func sugarText(fd Field, neg string, m map[string]any) (string, bool) {
	if len(m) != 1 || fd.Nested == "" {
		return "", false
	}
	for path, v := range m {
		c, ok := v.(map[string]any)
		if !ok || len(c) != 1 {
			return "", false
		}
		for op, val := range c {
			vals, ok := sugarValues(fd, path, op, val)
			if !ok {
				return "", false
			}
			if neg == "" && (op == "neq" || op == "nin") {
				return "", false
			}
			if op == "neq" || op == "nin" {
				neg = "-"
			}
			return neg + fieldName(fd) + ":" + strings.Join(vals, ","), true
		}
	}
	return "", false
}

func sugarValues(fd Field, path, op string, v any) ([]string, bool) {
	var raw []any
	switch op {
	case "eq", "neq", "eqIgnoreCase":
		raw = []any{v}
	case "in", "nin":
		raw = asList(v)
		if len(raw) < 2 {
			return nil, false
		}
	}
	if len(raw) == 0 || (op == "eqIgnoreCase") != (path == "name") {
		return nil, false
	}
	out := make([]string, 0, len(raw))
	for _, r := range raw {
		s, ok := r.(string)
		if !ok || relSugar(fd, s) != path || !wordSafe(s) && !quotable(s) {
			return nil, false
		}
		out = append(out, wordOrQuote(s))
	}
	return out, true
}
