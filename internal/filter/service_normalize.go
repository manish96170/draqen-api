package filter

import "sort"

const maxPasses = 8

// Normalize returns the canonical form of ast (F07 4.7) and never mutates it. It is idempotent, independent of the order of keys,
// and, elements of and/or, and keeps the user's intent (no `me`, no duration is resolved). Numbers become float64.
func Normalize(ast AST) AST {
	cur := normObject(copyMap(ast))
	for i := 0; i < maxPasses; i++ {
		next := normObject(copyMap(cur))
		if string(Canonical(next)) == string(Canonical(cur)) {
			return next
		}
		cur = next
	}
	return cur
}

// normObject normalizes one filter object (children first), then flattens and merges its conjuncts.
func normObject(f map[string]any) map[string]any {
	var atoms []map[string]any
	for k, v := range f {
		switch k {
		case "and":
			for _, el := range asList(v) {
				if m, ok := el.(map[string]any); ok {
					atoms = append(atoms, split(normObject(m))...)
				}
			}
		case "or":
			if o := normOr(asList(v)); o != nil {
				atoms = append(atoms, split(o)...)
			}
		default:
			atoms = append(atoms, splitCmp(k, normField(v))...)
		}
	}
	return mergeAtoms(atoms)
}

// splitCmp breaks a comparator-only object into one atom per operator, so the merge below does not depend on how the conjuncts were
// grouped on input (`{p:{gte:1,in:A}}` and `{p:{gte:1}}` plus `{p:{in:A}}` normalize the same).
func splitCmp(k string, v any) []map[string]any {
	if m, ok := v.(map[string]any); ok && len(m) > 1 && onlyComparators(m) {
		out := make([]map[string]any, 0, len(m))
		for op, x := range m {
			out = append(out, map[string]any{k: map[string]any{op: x}})
		}
		return out
	}
	return []map[string]any{{k: v}}
}

// split turns a normalized object into single-key atoms; its own `and` leftovers are expanded.
func split(m map[string]any) []map[string]any {
	var out []map[string]any
	for k, v := range m {
		if k == "and" {
			for _, el := range asList(v) {
				out = append(out, el.(map[string]any))
			}
			continue
		}
		out = append(out, splitCmp(k, v)...)
	}
	return out
}

// normOr normalizes the elements of an or. An empty element is true, so the whole or is true and dropped; an empty or is false and is
// kept; a single element is unwrapped by the caller through the atoms; nested or elements are flattened; elements are sorted and deduped.
func normOr(list []any) map[string]any {
	if len(list) == 0 {
		return map[string]any{"or": []any{}}
	}
	var els []any
	for _, el := range list {
		m, _ := el.(map[string]any)
		n := normObject(m)
		if len(n) == 0 {
			return nil
		}
		if o, only := n["or"]; only && len(n) == 1 {
			els = append(els, asList(o)...)
			continue
		}
		els = append(els, n)
	}
	els = sortDedupe(els)
	if len(els) == 1 {
		return els[0].(map[string]any)
	}
	return map[string]any{"or": els}
}

// normField normalizes the value of a registry key: comparator lists are sorted and deduped, quantifier filters and nested filters are
// normalized, and `{some: F}` with a non-empty F is replaced by F (rule 3).
func normField(v any) any {
	m, ok := v.(map[string]any)
	if !ok {
		return copyVal(v)
	}
	out := map[string]any{}
	nested := map[string]any{}
	for k, x := range m {
		switch {
		case k == "in" || k == "nin":
			out[k] = normList(asList(x))
		case comparatorOps[k]:
			out[k] = copyVal(x)
		case quantifiers[k]:
			if xm, ok := x.(map[string]any); ok {
				out[k] = normObject(xm)
			} else {
				out[k] = copyVal(x)
			}
		default:
			nested[k] = x
		}
	}
	if len(nested) > 0 {
		for k, x := range normObject(nested) {
			out[k] = x
		}
	}
	if s, only := out["some"].(map[string]any); only && len(out) == 1 && len(s) > 0 {
		return s
	}
	return out
}

func normList(l []any) []any {
	if l == nil {
		return []any{}
	}
	return sortDedupe(copyList(l))
}

// sortDedupe orders numbers numerically before strings lexicographically before other values by canonical JSON, and drops equal values.
func sortDedupe(l []any) []any {
	sort.SliceStable(l, func(i, j int) bool { return less(l[i], l[j]) })
	out := l[:0]
	for _, x := range l {
		if len(out) == 0 || string(canonicalAny(out[len(out)-1])) != string(canonicalAny(x)) {
			out = append(out, x)
		}
	}
	return out
}

func rank(v any) int {
	switch v.(type) {
	case float64:
		return 0
	case string:
		return 1
	}
	return 2
}

func less(a, b any) bool {
	ra, rb := rank(a), rank(b)
	if ra != rb {
		return ra < rb
	}
	switch x := a.(type) {
	case float64:
		return x < b.(float64)
	case string:
		return x < b.(string)
	}
	return string(canonicalAny(a)) < string(canonicalAny(b))
}
