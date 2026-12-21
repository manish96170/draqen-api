package filter

import "testing"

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
	n := 0
	for _, key := range []string{"assignee", "state", "labels"} {
		for _, o := range objs {
			one := AST{key: o}
			docs := []AST{one, {"and": []any{map[string]any(one), map[string]any{"priority": map[string]any{"eq": 1.0}}}},
				{"or": []any{map[string]any(one), map[string]any{"title": map[string]any{"eq": "t"}}}},
				{"or": []any{map[string]any{"and": []any{map[string]any(one), map[string]any{key: map[string]any{"none": map[string]any{"name": map[string]any{"eq": "z"}}}}}}, map[string]any{"has_sla": map[string]any{"eq": true}}}}}
			for _, a := range docs {
				if _, probs := Validate(Ctx{MemberType: "internal"}, EntityIssue, a); len(probs) > 0 {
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
	t.Logf("%d combinations", n)
}
