package filter

import "sort"

// mergeAtoms builds the object of a set of single-key atoms: atoms are put in a canonical order, comparator-only atoms of one key are
// merged into the first bucket without an operator clash (rule 2), identical atoms collapse, and what cannot merge is kept in `and`.
func mergeAtoms(atoms []map[string]any) map[string]any {
	sort.SliceStable(atoms, func(i, j int) bool { return atomLess(atoms[i], atoms[j]) })
	res := map[string]any{}
	var rest []any
	for _, a := range atoms {
		for k, v := range a {
			if k == "or" {
				if cur, ok := res[k]; ok && string(canonicalAny(cur)) != string(canonicalAny(v)) {
					rest = append(rest, a)
				} else {
					res[k] = v
				}
				continue
			}
			cur, ok := res[k]
			switch {
			case !ok:
				res[k] = v
			case sameValue(cur, v):
			case mergeComparators(cur, v):
			default:
				rest = append(rest, a)
			}
		}
	}
	if len(rest) > 0 {
		res["and"] = sortDedupe(rest)
	}
	return res
}

func sameValue(a, b any) bool { return string(canonicalAny(a)) == string(canonicalAny(b)) }

// mergeComparators merges b into a when both are objects of comparator operators only; an operator present in both must carry the same value (x AND x is x).
func mergeComparators(a, b any) bool {
	am, aok := a.(map[string]any)
	bm, bok := b.(map[string]any)
	if !aok || !bok || !onlyComparators(am) || !onlyComparators(bm) {
		return false
	}
	for k, v := range bm {
		if cur, clash := am[k]; clash && !sameValue(cur, v) {
			return false
		}
	}
	for k, v := range bm {
		am[k] = v
	}
	return true
}

func onlyComparators(m map[string]any) bool {
	for k := range m {
		if !comparatorOps[k] {
			return false
		}
	}
	return len(m) > 0
}

func atomLess(a, b map[string]any) bool {
	ka, kb := onlyKey(a), onlyKey(b)
	if ka != kb {
		return ka < kb
	}
	return string(canonicalAny(a[ka])) < string(canonicalAny(b[kb]))
}

func onlyKey(m map[string]any) string {
	for k := range m {
		return k
	}
	return ""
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
