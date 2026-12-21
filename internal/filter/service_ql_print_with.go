package filter

import (
	"strings"
)

// verbatimOp reports whether a comparator needs its `.name:` spelling (F07 8.4.5a): a list of fewer than two values (`in` of one value
// would read back as `eq`), or a comparator on a relation key whose values the field sugar would route to a nested field.
func verbatimOp(fd Field, op string, v any) bool {
	switch op {
	case "in", "nin":
		if len(asList(v)) < 2 {
			return true
		}
	case "eq", "neq":
	default:
		return false
	}
	if fd.Nested == "" {
		return false
	}
	vals := asList(v)
	if op == "eq" || op == "neq" {
		vals = []any{v}
	}
	for _, x := range vals {
		if s, ok := x.(string); !ok || relSugar(fd, s) != "" {
			return true
		}
	}
	return false
}

// verbatimText renders `name.op:v`, `name.op:a,b` or `name.op:()`.
func verbatimText(name, op string, v any) (string, bool) {
	if op == "eq" || op == "neq" {
		s, ok := valueText(v)
		return name + "." + op + ":" + s, ok
	}
	l := asList(v)
	if len(l) == 0 {
		return name + "." + op + ":()", true
	}
	vals := make([]string, 0, len(l))
	for _, x := range l {
		s, ok := valueText(x)
		if !ok {
			return "", false
		}
		vals = append(vals, s)
	}
	return name + "." + op + ":" + strings.Join(vals, ","), true
}

// with renders a key object of several members as f.with:( ... ): comparators by name, then quantifiers by name, then the terms on
// fields of the related entity. The members are ANDed, so their order is fixed here, not by the document.
func (pr printer) with(sc qscope, fd Field, cmps, quants []string, obj map[string]any, depth int) ([]string, bool) {
	ns, found := sc.nested(fd.Nested)
	if depth+1 > MaxQueryNesting || !found && (len(quants) > 0 || fd.Nested != "") {
		return nil, false
	}
	var members []string
	for _, op := range cmps {
		t, ok := pr.memberCmp(fd, op, obj[op])
		if !ok {
			return nil, false
		}
		members = append(members, t)
	}
	for _, q := range quants {
		m, ok := obj[q].(map[string]any)
		if !ok || depth+2 > MaxQueryNesting {
			return nil, false
		}
		ts, ok := pr.object(ns, m, depth+2)
		if !ok || len(ts) == 0 && len(m) > 0 {
			return nil, false
		}
		members = append(members, "."+q+":("+strings.Join(ts, " ")+")")
	}
	if !found {
		return pr.closeWith(fd, members)
	}
	rest := map[string]any{}
	for k, v := range obj {
		if !comparatorOps[k] && !quantifiers[k] {
			rest[k] = v
		}
	}
	if len(rest) > 0 {
		ts, ok := pr.object(ns, rest, depth+1)
		if !ok {
			return nil, false
		}
		members = append(members, ts...)
	}
	return pr.closeWith(fd, members)
}

func (pr printer) closeWith(fd Field, members []string) ([]string, bool) {
	if len(members) < 2 {
		return nil, false
	}
	return []string{fieldName(fd) + ".with:(" + strings.Join(members, " ") + ")"}, true
}

func (pr printer) memberCmp(fd Field, op string, v any) (string, bool) {
	switch op {
	case "null":
		b, ok := v.(bool)
		return map[bool]string{true: ".null:true", false: ".null:false"}[b], ok
	case "eq", "neq", "in", "nin":
		t, ok := verbatimText("", op, v)
		return t, ok
	}
	if !comparatorOps[op] {
		return "", false
	}
	t, ok := valueText(v)
	return "." + op + ":" + t, ok
}
