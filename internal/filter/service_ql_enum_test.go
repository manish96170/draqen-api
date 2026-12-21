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
	valid, skipped := 0, 0
	for _, e := range []Entity{EntityIssue, EntityProject, EntityCustomer} {
		for _, a := range enumCases() {
			ctx := Ctx{MemberType: "internal", Has: func(string) bool { return true }}
			if _, probs := Validate(ctx, e, a); len(probs) > 0 {
				continue
			}
			if scalarEmptyObject(e, a) {
				skipped++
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
	t.Logf("%d valid enumerated ASTs printed, %d scalarEmptyObject excluded", valid, skipped)
}

// scalarEmptyObject is the one valid shape P1 does not cover: an empty object on a key that is not a relation. Validate accepts it (walker.field in
// service_validate_rel.go loops over zero members and reports nothing), the F07 doc calls it invalid, and the printer has no spelling.
// OWNER/MICHAEL: reject in Validate, add a spelling, or document the exception (see the PR body). Not decided here.
func scalarEmptyObject(e Entity, a AST) bool {
	for k, v := range a {
		if m, ok := v.(map[string]any); ok && len(m) == 0 {
			if f, ok := Lookup(e, k); ok && f.Nested == "" {
				return true
			}
		}
	}
	return false
}

// TestScalarEmptyObjectIsAcceptedByValidate pins the current behaviour; it must fail when the decision changes Validate or the printer.
func TestScalarEmptyObjectIsAcceptedByValidate(t *testing.T) {
	a := AST{"priority": map[string]any{}}
	if _, probs := Validate(Ctx{MemberType: "internal"}, EntityIssue, a); len(probs) > 0 {
		t.Fatalf("Validate now rejects it: %v (drop the exclusion)", probs)
	}
	if text, err := Print(EntityIssue, a, PrintOpts{}); err == nil {
		t.Fatalf("now printable as %q (drop the exclusion)", text)
	}
}
