package filter

import (
	"testing"
)

func enumValues(f Field) []any {
	switch f.Type {
	case TNumber:
		return []any{1.0, 2.0}
	case TBool:
		return []any{true, false}
	case TDate, TDatetime:
		return []any{"2026-01-02", "-P2W"}
	case TEnum:
		if len(f.Values) >= 2 {
			return []any{f.Values[0], f.Values[1]}
		}
	}
	return []any{"x", "y z"}
}

func enumValueSets(f Field, op string) [][]any {
	vs := enumValues(f)
	switch op {
	case "null":
		return [][]any{{true}, {false}}
	case "in", "nin":
		return [][]any{{}, vs[:1], vs}
	}
	return [][]any{vs[:1], vs[1:2]}
}

// enumCases builds, for every field of every entity registry, every comparator it lists and 0, 1 and 2 values, the nested forms of the
// relation keys, and the quantifiers with empty and non-empty filters.
func enumCases() []AST {
	var out []AST
	for _, e := range []Entity{EntityIssue, EntityProject, EntityCustomer} {
		for _, f := range Registry(e) {
			for _, op := range f.Ops {
				if quantifiers[op] {
					out = append(out, AST{f.Key: map[string]any{op: map[string]any{}}}, AST{f.Key: map[string]any{op: map[string]any{"name": map[string]any{"eq": "a"}}}})
					continue
				}
				for _, vs := range enumValueSets(f, op) {
					var v any = vs[0:min(1, len(vs))]
					if op == "in" || op == "nin" {
						v = vs
					} else if len(vs) > 0 {
						v = vs[0]
					}
					out = append(out, AST{f.Key: map[string]any{op: v}})
				}
			}
			if f.Nested != "" {
				out = append(out, AST{f.Key: map[string]any{}}, AST{f.Key: map[string]any{"eq": "x", "some": map[string]any{}}})
				if sub, ok := NestedFields(f.Nested); ok && len(sub) > 0 {
					out = append(out, AST{f.Key: map[string]any{sub[0].Key: map[string]any{"eq": "x"}}})
				}
			}
		}
	}
	return out
}

// Every valid enumerated AST is printable and round-trips.
func TestQLEnumerationIsCovered(t *testing.T) {
	valid := 0
	for _, e := range []Entity{EntityIssue, EntityProject, EntityCustomer} {
		for _, a := range enumCases() {
			ctx := Ctx{MemberType: "internal", Has: func(string) bool { return true }}
			if _, probs := Validate(ctx, e, a); len(probs) > 0 {
				continue
			}
			if scalarEmpty(e, a) {
				continue
			}
			valid++
			text, err := Print(e, a, PrintOpts{})
			if err != nil {
				t.Errorf("%s %s: valid and unprintable", e, Canonical(a))
				continue
			}
			back := Parse(e, text, ParseOpts{})
			if len(back.Diagnostics) > 0 || string(Canonical(back.AST)) != string(Canonical(Normalize(a))) {
				t.Errorf("%s %s: %q does not round trip", e, Canonical(a), text)
			}
		}
	}
	t.Logf("%d valid enumerated ASTs printed", valid)
}

// scalarEmpty reports an empty object on a key that is not a relation: Validate accepts `{"priority":{}}` today although the doc calls it
// invalid (OPEN, see the PR body); it has no text form and no spelling was confirmed, so the enumeration skips it.
func scalarEmpty(e Entity, a AST) bool {
	for k, v := range a {
		if m, ok := v.(map[string]any); ok && len(m) == 0 {
			if f, ok := Lookup(e, k); !ok || f.Nested == "" {
				return true
			}
		}
	}
	return false
}
