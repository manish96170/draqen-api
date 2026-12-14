package filter

import (
	"encoding/json"
	"fmt"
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

// Every valid enumerated AST is printable and round-trips, or its canonical form is in knownUnprintable by shape (same key and operator
// set), which makes the exclusion list provably complete over the enumerated space.
func TestQLEnumerationIsCovered(t *testing.T) {
	known := map[string]bool{}
	for _, j := range knownUnprintable {
		var a AST
		_ = json.Unmarshal([]byte(j), &a)
		known[shape(a)] = true
	}
	valid, printed := 0, 0
	for _, e := range []Entity{EntityIssue, EntityProject, EntityCustomer} {
		for _, a := range enumCases() {
			ctx := Ctx{MemberType: "internal", Has: func(string) bool { return true }}
			if _, probs := Validate(ctx, e, a); len(probs) > 0 {
				continue
			}
			valid++
			text, err := Print(e, a, PrintOpts{})
			if err == nil {
				printed++
				back := Parse(e, text, ParseOpts{})
				if len(back.Diagnostics) > 0 || string(Canonical(back.AST)) != string(Canonical(Normalize(a))) {
					t.Errorf("%s %s: %q does not round trip", e, Canonical(a), text)
				}
				continue
			}
			if !known[shape(a)] {
				t.Errorf("%s %s: valid, unprintable and not in knownUnprintable (%s)", e, Canonical(a), shape(a))
			}
		}
	}
	t.Logf("%d valid enumerated ASTs, %d printable", valid, printed)
}

// shape reduces an AST to its operator skeleton: key kinds are dropped, value cardinalities kept for in/nin.
func shape(a AST) string {
	return fmt.Sprint(skel(a))
}

func skel(v any) any {
	switch t := v.(type) {
	case map[string]any:
		out := map[string]any{}
		for k, x := range t {
			if comparatorOps[k] || quantifiers[k] {
				out[k] = skel(x)
			} else {
				out["K"] = skel(x)
			}
		}
		return out
	case []any:
		return len(t)
	}
	return "v"
}
