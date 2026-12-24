package filter

import (
	"context"
	"errors"
	"testing"
)

func TestKleeneTables(t *testing.T) {
	all := []Tri{TriFalse, TriUnknown, TriTrue}
	andT := map[[2]Tri]Tri{}
	for _, a := range all {
		for _, b := range all {
			w := TriUnknown
			if a == TriFalse || b == TriFalse {
				w = TriFalse
			} else if a == TriTrue && b == TriTrue {
				w = TriTrue
			}
			andT[[2]Tri{a, b}] = w
			if got := a.and(b); got != w {
				t.Fatalf("%v and %v = %v", a, b, got)
			}
			if got := a.not().or(b.not()).not(); got != w {
				t.Fatalf("de morgan %v %v", a, b)
			}
		}
	}
	if TriUnknown.not() != TriUnknown || TriTrue.or(TriUnknown) != TriTrue || TriFalse.or(TriUnknown) != TriUnknown {
		t.Fatal("or/not table")
	}
	// the same tables through the document: priority absent = unknown, eq 1 on 1 = true, eq 0 on 1 = false
	leaf := map[Tri]AST{TriTrue: cmp("priority", "eq", 1.0), TriFalse: cmp("priority", "eq", 0.0), TriUnknown: cmp("estimate", "eq", 1.0)}
	row := Snapshot{"priority": 1}
	for _, a := range all {
		for _, b := range all {
			mustTri(t, AST{"and": []any{map[string]any(leaf[a]), map[string]any(leaf[b])}}, row, andT[[2]Tri{a, b}])
			mustTri(t, AST{"or": []any{map[string]any(leaf[a]), map[string]any(leaf[b])}}, row, a.or(b))
		}
	}
	if _, err := evalTri(t, evCtx(), AST{"or": []any{}}, row); err == nil {
		t.Fatal("empty or is invalid")
	}
	mustTri(t, AST{"and": []any{}}, row, TriTrue)
}

func TestEvaluateMalformed(t *testing.T) {
	row := Snapshot{"priority": 1}
	ec := evCtx()
	deep := map[string]any{"priority": map[string]any{"eq": 1.0}}
	for i := 0; i < 8; i++ {
		deep = map[string]any{"and": []any{deep}}
	}
	many := []any{}
	for i := 0; i < 51; i++ {
		many = append(many, map[string]any{"priority": map[string]any{"eq": 1.0}})
	}
	for name, ast := range map[string]AST{
		"deep": deep, "wide": {"and": many}, "nil node": {"and": []any{nil}}, "nil field": {"priority": nil},
		"unknown op": {"priority": map[string]any{"approx": 1.0}}, "bad operand": {"priority": map[string]any{"eq": "x"}},
		"op on wrong type": {"priority": map[string]any{"contains": "x"}}, "or empty": {"or": []any{}}, "and not array": {"and": 1.0},
		"nested nil": {"assignee": map[string]any{"some": nil}}, "huge in": {"priority": map[string]any{"in": make([]any, 500)}},
	} {
		t.Run(name, func(t *testing.T) {
			defer func() {
				if r := recover(); r != nil {
					t.Fatalf("panic: %v", r)
				}
			}()
			_, err := EvaluateTri(context.Background(), ec, EntityIssue, Normalized{AST: ast}, row)
			if err == nil {
				t.Fatal("expected an error")
			}
		})
	}
	for _, snap := range []Snapshot{{"priority": "x"}, {"priority": []any{1}}, {"assignee": "u"}, {"assignee": []any{1}}, {"due_date": 5}, {"title": 3}} {
		for _, a := range []AST{cmp("priority", "eq", 1.0), cmp("assignee", "eq", evU1), cmp("due_date", "eq", "P0D"), cmp("title", "eq", "a")} {
			_, _ = evalTri(t, ec, a, snap)
		}
	}
}

func TestEvaluateCancelAndBudget(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	n := Normalize(AST{"and": []any{map[string]any{"priority": map[string]any{"eq": 1.0}}}})
	if _, err := EvaluateTri(ctx, evCtx(), EntityIssue, Normalized{AST: n}, Snapshot{"priority": 1}); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancel: %v", err)
	}
	rows := make([]any, 200000)
	for i := range rows {
		rows[i] = Snapshot{"id": evU2, "name": "x"}
	}
	same := map[string]any{"assignee": map[string]any{"every": map[string]any{"name": map[string]any{"eq": "x"}}}}
	ast := AST{"and": []any{same, same, same, same, same, same, same, same}}
	_, err := EvaluateTri(context.Background(), evCtx(), EntityIssue, Normalized{AST: ast}, Snapshot{"assignee": rows})
	if !errors.Is(err, ErrTooComplex) {
		t.Fatalf("budget: %v", err)
	}
}

func TestEvaluateBoolResult(t *testing.T) {
	n := Normalize(cmp("priority", "eq", 1.0))
	nn := Normalized{AST: n}
	if ok, err := Evaluate(context.Background(), evCtx(), EntityIssue, nn, Snapshot{"priority": 1}); !ok || err != nil {
		t.Fatal(ok, err)
	}
	if _, err := Evaluate(context.Background(), evCtx(), EntityIssue, nn, Snapshot{}); !errors.Is(err, ErrIndeterminate) {
		t.Fatal(err)
	}
}
