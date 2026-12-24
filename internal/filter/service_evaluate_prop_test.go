package filter

import (
	"context"
	"encoding/json"
	"math/rand"
	"testing"
	"time"
)

var propRows = func() []Snapshot {
	u := func(n int) Snapshot {
		return Snapshot{"id": fmtUUID(n), "name": []string{"Ann", "Bo", "w0", "Fix"}[n%4]}
	}
	var out []Snapshot
	r := rand.New(rand.NewSource(7))
	for i := 0; i < 40; i++ {
		row := Snapshot{}
		set := func(k string, v any) {
			if r.Intn(5) != 0 {
				row[k] = v
			}
		}
		set("priority", float64(r.Intn(5)))
		set("title", []string{"Fix", "w0 w1", "Straße", "é", ""}[r.Intn(5)])
		set("due_date", []any{nil, "2026-12-25", "2027-01-01", "2025-01-01"}[r.Intn(4)])
		set("has_sla", r.Intn(2) == 0)
		set("origin", []string{"synced", "native"}[r.Intn(2)])
		set("assignee", []any{u(r.Intn(4)), u(r.Intn(4))}[:r.Intn(3)])
		set("labels", []any{u(r.Intn(4))}[:r.Intn(2)])
		set("state", Snapshot{"id": fmtUUID(9), "type": []string{"started", "backlog"}[r.Intn(2)]})
		set("team", Snapshot{"id": fmtUUID(r.Intn(3))})
		out = append(out, row)
	}
	return out
}()

func fmtUUID(n int) string {
	return "00000000-0000-4000-8000-" + string(rune('0'+n/10)) + string(rune('0'+n%10)) + "0000000000"
}

// TestEvaluatePrefilterSound: on random valid filters and snapshots Evaluate never panics, and whenever Prefilter says False the
// evaluator does not say True (a prefilter that rejects a matching row would lose a view match).
func TestEvaluatePrefilterSound(t *testing.T) {
	ec := evCtx()
	ec.Viewer = Viewer{UserID: fmtUUID(1), TeamIDs: []string{fmtUUID(1)}}
	rejected := 0
	for seed := int64(0); seed < 600; seed++ {
		g := qgen{rand.New(rand.NewSource(seed))}
		ast := AST(g.filter(0))
		n := Normalize(ast)
		nn := Normalized{AST: n, Hash: Hash(n)}
		if _, probs := Validate(ec.Access, EntityIssue, n); len(probs) > 0 {
			continue
		}
		pf := Prefilter(EntityIssue, nn)
		for _, row := range propRows {
			tri, err := EvaluateTri(context.Background(), ec, EntityIssue, nn, row)
			p := pf(row)
			if p == TriTrue {
				t.Fatalf("prefilter answered true: %v", ast)
			}
			if p == TriFalse {
				rejected++
				if err == nil && tri == TriTrue {
					b, _ := json.Marshal(n)
					t.Fatalf("unsound prefilter on %s row %v", b, row)
				}
			}
		}
	}
	if rejected == 0 {
		t.Fatal("prefilter never rejected anything: the property is vacuous")
	}
}

func TestPrefilterShape(t *testing.T) {
	pf := func(a AST) func(Snapshot) Tri {
		n := Normalize(a)
		return Prefilter(EntityIssue, Normalized{AST: n})
	}
	f := pf(AST{"priority": map[string]any{"eq": 1.0}, "or": []any{map[string]any{"priority": map[string]any{"eq": 2.0}}, map[string]any{"has_sla": map[string]any{"eq": true}}}})
	if f(Snapshot{"priority": 1}) != TriUnknown || f(Snapshot{"priority": 3}) != TriFalse || f(Snapshot{}) != TriUnknown {
		t.Fatal("conjunctive top level only")
	}
	g := pf(AST{"or": []any{map[string]any{"priority": map[string]any{"eq": 1.0}}, map[string]any{"priority": map[string]any{"eq": 2.0}}}})
	if g(Snapshot{"priority": 4}) != TriUnknown {
		t.Fatal("or is never used")
	}
	if pf(AST{"assignee": map[string]any{"eq": "me"}})(Snapshot{"assignee": nil}) != TriUnknown {
		t.Fatal("me is skipped")
	}
	if Prefilter(EntityProject, Normalized{AST: AST{"priority": map[string]any{"eq": 1.0}}})(Snapshot{"priority": 3}) != TriUnknown {
		t.Fatal("projects have no prefilter")
	}
}

func FuzzEvaluate(f *testing.F) {
	f.Add(`{"priority":{"eq":1}}`, `{"priority":1}`, uint8(0))
	f.Add(`{"assignee":{"some":{"name":{"eqIgnoreCase":"a"}}},"or":[{"title":{"contains":"x"}}]}`, `{"assignee":[{"id":"a","name":"A"}],"title":"X"}`, uint8(0))
	f.Add(`{"due_date":{"lt":"-P1D"},"created_at":{"eq":"P0D"}}`, `{"due_date":"2026-01-01","created_at":"2026-12-25T00:00:00Z"}`, uint8(1))
	f.Add(`{"labels":{"every":{"name":{"eq":"b"}}}}`, `{"labels":["x",null,{"name":"b"}]}`, uint8(2))
	f.Fuzz(func(t *testing.T, a, r string, which uint8) {
		var ast AST
		var row Snapshot
		if json.Unmarshal([]byte(a), &ast) != nil || json.Unmarshal([]byte(r), &row) != nil {
			return
		}
		e := []Entity{EntityIssue, EntityProject, EntityCustomer}[int(which)%3]
		ec := evCtx()
		ec.Rel.Now = time.Date(2026, 12, 25, 1, 0, 0, 0, time.UTC)
		n := Normalize(ast)
		nn := Normalized{AST: n}
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		tri, err := EvaluateTri(ctx, ec, e, nn, row)
		tri2, err2 := EvaluateTri(ctx, ec, e, nn, row)
		if tri != tri2 || (err == nil) != (err2 == nil) {
			t.Fatalf("not deterministic")
		}
		p := Prefilter(e, nn)(row)
		if p == TriFalse && err == nil && tri == TriTrue {
			t.Fatalf("unsound prefilter")
		}
	})
}
