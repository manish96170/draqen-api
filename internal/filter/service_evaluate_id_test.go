package filter

import (
	"context"
	"errors"
	"testing"
)

func TestEvaluateIDsMeMine(t *testing.T) {
	u1, u2 := Snapshot{"id": evU1, "name": "Ann"}, Snapshot{"id": evU2, "name": "Bo"}
	mustTri(t, cmp("assignee", "eq", "me"), Snapshot{"assignee": []any{u1}}, TriTrue)
	mustTri(t, cmp("assignee", "eq", "me"), Snapshot{"assignee": []any{u2}}, TriFalse)
	mustTri(t, cmp("assignee", "neq", "me"), Snapshot{"assignee": []any{}}, TriTrue)
	mustTri(t, cmp("assignee", "neq", "me"), Snapshot{"assignee": nil}, TriTrue)
	mustTri(t, cmp("assignee", "null", true), Snapshot{"assignee": nil}, TriTrue)
	mustTri(t, cmp("assignee", "nin", []any{evU1}), Snapshot{"assignee": []any{u1, u2}}, TriFalse)
	mustTri(t, cmp("creator", "eq", "me"), Snapshot{"creator": u1}, TriTrue)
	mustTri(t, cmp("creator", "eq", "me"), Snapshot{"creator": evU1}, TriTrue)
	if _, err := evalTri(t, evCtx(), cmp("creator", "eq", "ME"), Snapshot{"creator": evU1}); !errors.Is(err, ErrUnknownReference) {
		t.Fatalf("ME is not me: %v", err)
	}
	mustTri(t, cmp("team", "eq", "mine"), Snapshot{"team": Snapshot{"id": evT1}}, TriTrue)
	mustTri(t, cmp("team", "eq", "mine"), Snapshot{"team": Snapshot{"id": "x"}}, TriFalse)
	mustTri(t, cmp("team", "neq", "mine"), Snapshot{"team": nil}, TriTrue)
	mustTri(t, cmp("assignee", "eq", "00000000-0000-4000-8000-00000000000A"), Snapshot{"assignee": []any{Snapshot{"id": "00000000-0000-4000-8000-00000000000a"}}}, TriTrue)

	ec := evCtx()
	ec.Viewer = Viewer{}
	if _, err := evalTri(t, ec, cmp("assignee", "eq", "me"), Snapshot{"assignee": nil}); !errors.Is(err, ErrMeUnavailable) {
		t.Fatalf("me without viewer: %v", err)
	}
	ec.Viewer = Viewer{UserID: evU1}
	got, err := evalTri(t, ec, cmp("team", "eq", "mine"), Snapshot{"team": Snapshot{"id": evT1}})
	if err != nil || got != TriFalse {
		t.Fatalf("mine without teams: %v %v", got, err)
	}
	if _, err := evalTri(t, ec, cmp("team", "eq", "DQ"), Snapshot{"team": Snapshot{"id": evT1}}); !errors.Is(err, ErrUnknownReference) {
		t.Fatalf("key without resolver: %v", err)
	}
}

type hiddenResolver struct{}

func (hiddenResolver) ResolveRef(context.Context, string, string) (string, RefStatus, error) {
	return "", RefHidden, nil
}

func TestEvaluateHiddenReferenceIsEmpty(t *testing.T) {
	ec := evCtx()
	ec.Resolver = hiddenResolver{}
	got, err := evalTri(t, ec, cmp("team", "eq", "SECRET"), Snapshot{"team": Snapshot{"id": evT1}})
	if err != nil || got != TriFalse {
		t.Fatalf("%v %v", got, err)
	}
	got, err = evalTri(t, ec, cmp("team", "nin", []any{"SECRET"}), Snapshot{"team": Snapshot{"id": evT1}})
	if err != nil || got != TriTrue {
		t.Fatalf("%v %v", got, err)
	}
}

func TestEvaluateFieldRefusal(t *testing.T) {
	ec := evCtx()
	ec.Access.MemberType = "guest"
	_, err := evalTri(t, ec, cmp("description", "null", true), Snapshot{"description": nil})
	var ie *InvalidFilterError
	if !errors.As(err, &ie) {
		t.Fatalf("guest on a non customer field: %v", err)
	}
	ec = evCtx()
	_, err = evalTri(t, ec, cmp("demand.revenue", "gt", 1.0), Snapshot{"demand.revenue": 5})
	if !errors.As(err, &ie) {
		t.Fatalf("missing atom: %v", err)
	}
	if _, err = evalTri(t, ec, cmp("nope", "eq", 1.0), Snapshot{}); !errors.As(err, &ie) {
		t.Fatalf("unknown field: %v", err)
	}
}

func TestEvaluateQuantifiers(t *testing.T) {
	ann, bo := Snapshot{"id": evU1, "name": "Ann"}, Snapshot{"id": evU2, "name": "Bo"}
	nameAnn := map[string]any{"name": map[string]any{"eq": "Ann"}}
	q := func(k string, f map[string]any) AST { return AST{"assignee": map[string]any{k: f}} }
	set := func(u ...Snapshot) Snapshot {
		l := []any{}
		for _, x := range u {
			l = append(l, x)
		}
		return Snapshot{"assignee": l}
	}
	for _, c := range []tc{
		{"some empty set", q("some", nameAnn), set(), TriFalse},
		{"every empty set", q("every", nameAnn), set(), TriTrue},
		{"none empty set", q("none", nameAnn), set(), TriTrue},
		{"some {} empty", q("some", map[string]any{}), set(), TriFalse},
		{"some {} one", q("some", map[string]any{}), set(bo), TriTrue},
		{"none {} empty", q("none", map[string]any{}), set(), TriTrue},
		{"none {} one", q("none", map[string]any{}), set(bo), TriFalse},
		{"every {} any", q("every", map[string]any{}), set(bo), TriTrue},
		{"some hit", q("some", nameAnn), set(ann, bo), TriTrue},
		{"every mixed", q("every", nameAnn), set(ann, bo), TriFalse},
		{"every all", q("every", nameAnn), set(ann), TriTrue},
		{"none hit", q("none", nameAnn), set(ann, bo), TriFalse},
		{"with: direct nested is some", AST{"assignee": nameAnn}, set(bo, ann), TriTrue},
		{"with: direct nested miss", AST{"assignee": nameAnn}, set(bo), TriFalse},
		{"nil relation is empty", q("some", nameAnn), Snapshot{"assignee": nil}, TriFalse},
		{"absent relation unknown", q("some", nameAnn), Snapshot{}, TriUnknown},
		{"absent relation none unknown", q("none", nameAnn), Snapshot{}, TriUnknown},
		{"to-one missing row", AST{"state": map[string]any{"type": map[string]any{"eq": "started"}}}, Snapshot{"state": nil}, TriFalse},
		{"to-one row", AST{"state": map[string]any{"type": map[string]any{"eq": "started"}}}, Snapshot{"state": Snapshot{"type": "started"}}, TriTrue},
		{"unknown nested value", q("some", nameAnn), set(Snapshot{"id": "x"}), TriUnknown},
	} {
		t.Run(c.name, func(t *testing.T) {
			mustTri(t, c.ast, c.row, c.want)
		})
	}
}
