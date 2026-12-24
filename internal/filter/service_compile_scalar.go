package filter

import (
	"math"
	"strconv"
)

// idCmp: eq and in are "equals one of" (to-many: has one of), neq and nin the null-safe complement (to-many: has none). One typed
// array parameter per comparator.
func (m *emitter) idCmp(fd Field, ref colRef, op string, operand any) (string, error) {
	ops, err := operands(op, operand)
	if err != nil {
		return "", err
	}
	raws := make([]string, len(ops))
	for i, o := range ops {
		s, ok := o.(string)
		if !ok {
			return "", bad("a string is expected")
		}
		raws[i] = s
	}
	set, err := ResolveIDs(m.ctx, m.cc.Resolver, m.cc.Viewer, fd.Type, raws)
	if err != nil {
		return "", err
	}
	ids := set.IDs
	if ids == nil {
		ids = []string{}
	}
	if positive(op) {
		m.pl.constrain(fd.Key, ids)
	}
	var pos string
	switch {
	case ref.many != nil:
		pos = m.existsOver(ref.many, "r."+ref.many.fk+" = ANY("+m.b.Arg(ids)+"::uuid[])")
	case len(ids) == 1 && (op == "eq" || op == "neq"):
		pos = ref.expr + " = " + m.b.Arg(ids[0]) + "::uuid"
	default:
		pos = ref.expr + " = ANY(" + m.b.Arg(ids) + "::uuid[])"
	}
	if positive(op) {
		return pos, nil
	}
	return negate(ref, pos), nil
}

// numParam binds a number: an integer field as int8, anything else as numeric through text (no float rounding on the way).
func numParam(fd Field, v any) (any, error) {
	f, ok := asFloat(v)
	if !ok || math.IsNaN(f) || math.IsInf(f, 0) {
		return nil, bad("a number is expected")
	}
	if fd.Integer {
		if f != math.Trunc(f) || math.Abs(f) > 1<<53 {
			return nil, bad("an integer is expected")
		}
		return int64(f), nil
	}
	return strconv.FormatFloat(f, 'f', -1, 64), nil
}

func (m *emitter) numCmp(fd Field, ref colRef, op string, operand any) (string, error) {
	ops, err := operands(op, operand)
	if err != nil {
		return "", err
	}
	vals := make([]any, len(ops))
	for i, o := range ops {
		if vals[i], err = numParam(fd, o); err != nil {
			return "", err
		}
	}
	sqlT, arr := "numeric", func(a any) string { return m.b.Arg(a) + "::text[]::numeric[]" }
	if fd.Integer {
		sqlT, arr = "int8", func(a any) string { return m.b.Arg(a) + "::int8[]" }
	}
	var pos string
	switch op {
	case "lt", "lte", "gt", "gte":
		pos = ref.expr + " " + map[string]string{"lt": "<", "lte": "<=", "gt": ">", "gte": ">="}[op] + " " + m.b.Arg(vals[0]) + "::" + sqlT
	case "eq", "neq":
		pos = ref.expr + " = " + m.b.Arg(vals[0]) + "::" + sqlT
	default:
		list := make([]any, len(vals))
		copy(list, vals)
		pos = ref.expr + " = ANY(" + arr(typedList(fd, list)) + ")"
	}
	if positive(op) {
		return pos, nil
	}
	return negate(ref, pos), nil
}

func typedList(fd Field, vals []any) any {
	if fd.Integer {
		out := make([]int64, len(vals))
		for i, v := range vals {
			out[i] = v.(int64)
		}
		return out
	}
	out := make([]string, len(vals))
	for i, v := range vals {
		out[i] = v.(string)
	}
	return out
}

func (m *emitter) boolCmp(ref colRef, op string, operand any) (string, error) {
	w, ok := operand.(bool)
	if !ok {
		return "", bad("a boolean is expected")
	}
	pos := ref.expr + " = " + m.b.Arg(w) + "::boolean"
	if op == "eq" {
		return pos, nil
	}
	return negate(ref, pos), nil
}

func (m *emitter) isNull(ref colRef, operand any) (string, error) {
	want, ok := operand.(bool)
	if !ok {
		return "", bad("null takes true or false")
	}
	if ref.many != nil {
		s := m.existsOver(ref.many, "")
		if want {
			return "NOT " + s, nil
		}
		return s, nil
	}
	if want {
		return ref.expr + " IS NULL", nil
	}
	return ref.expr + " IS NOT NULL", nil
}

// negate is the null-safe negation of a positive predicate on a column (neq, nin, not*): a NULL column matches.
func negate(ref colRef, pos string) string {
	if ref.many != nil {
		return "NOT " + pos
	}
	return "(" + ref.expr + " IS NULL OR NOT (" + pos + "))"
}
