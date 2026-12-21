package filter

import (
	"sort"
	"strings"
	"testing"
)

// withMembers lists member objects of one key; combos of any two or three of them, and and/or/not-style compositions, are enumerated.
var withMembers = []map[string]any{
	{"eq": "x"}, {"neq": "x"}, {"in": []any{}}, {"in": []any{"a", "b"}}, {"nin": []any{"a"}}, {"null": true}, {"null": false},
	{"some": map[string]any{}}, {"none": map[string]any{}}, {"every": map[string]any{}},
	{"some": map[string]any{"name": map[string]any{"eq": "a"}}}, {"none": map[string]any{"name": map[string]any{"eqIgnoreCase": "b"}}},
	{"name": map[string]any{"eq": "c"}}, {"id": map[string]any{"neq": "me"}},
}

func mergeMembers(ms ...map[string]any) map[string]any {
	out := map[string]any{}
	for _, m := range ms {
		for k, v := range m {
			out[k] = v
		}
	}
	return out
}

func TestQLWithCombinationsRoundTrip(t *testing.T) {
	var objs []map[string]any
	for i, a := range withMembers {
		objs = append(objs, a)
		for j := i + 1; j < len(withMembers); j++ {
			objs = append(objs, mergeMembers(a, withMembers[j]))
			for k := j + 1; k < len(withMembers); k++ {
				objs = append(objs, mergeMembers(a, withMembers[j], withMembers[k]))
			}
		}
	}
	total, n := 0, 0
	rejected := map[string]int{}
	for _, key := range []string{"assignee", "state", "labels"} {
		for _, o := range objs {
			one := AST{key: o}
			docs := []AST{one, {"and": []any{map[string]any(one), map[string]any{"priority": map[string]any{"eq": 1.0}}}},
				{"or": []any{map[string]any(one), map[string]any{"title": map[string]any{"eq": "t"}}}},
				{"or": []any{map[string]any{"and": []any{map[string]any(one), map[string]any{key: map[string]any{"none": map[string]any{"name": map[string]any{"eq": "z"}}}}}}, map[string]any{"has_sla": map[string]any{"eq": true}}}}}
			for _, a := range docs {
				total++
				if _, probs := Validate(Ctx{MemberType: "internal"}, EntityIssue, a); len(probs) > 0 {
					if key != "state" || !onlyStateQuantifierProblems(probs) {
						t.Fatalf("%s: rejected outside the state-quantifier class: %v", Canonical(a), probs)
					}
					rejected[key+" "+strings.Join(sortedCodes(probs), "+")]++
					continue
				}
				n++
				text, err := Print(EntityIssue, a, PrintOpts{})
				if err != nil {
					t.Fatalf("%s: valid and unprintable", Canonical(a))
				}
				back := Parse(EntityIssue, text, ParseOpts{})
				if len(back.Diagnostics) > 0 || string(Canonical(back.AST)) != string(Canonical(Normalize(a))) {
					t.Fatalf("%s: %q parses to %s (%v)", Canonical(a), text, Canonical(back.AST), back.Diagnostics)
				}
			}
		}
	}
	checkAccounting(t, total, n, rejected)
}

func sortedCodes(ps []Problem) []string {
	m := map[string]bool{}
	for _, p := range ps {
		m[p.Code] = true
	}
	var out []string
	for c := range m {
		out = append(out, c)
	}
	sort.Strings(out)
	return out
}

// onlyStateQuantifierProblems reports whether every problem is filter.bad_operator at a path ending in state.<quantifier>.
func onlyStateQuantifierProblems(ps []Problem) bool {
	for _, p := range ps {
		seg := strings.Split(p.Path, ".")
		if p.Code != CodeBadOperator || len(seg) < 2 || seg[len(seg)-2] != "state" || !quantifiers[seg[len(seg)-1]] {
			return false
		}
	}
	return len(ps) > 0
}
