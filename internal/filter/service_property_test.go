package filter

import (
	"fmt"
	"math/rand"
	"testing"
)

// gen builds a random valid issue filter from the registry (seeded, so a failure prints a reproducible seed).
type gen struct{ r *rand.Rand }

var genKeys = []string{"priority", "title", "assignee", "labels", "due_date", "state", "has_sla", "estimate", "origin"}

func (g gen) filter(depth int) map[string]any {
	f := map[string]any{}
	for i, n := 0, g.r.Intn(3); i <= n; i++ {
		switch {
		case depth < 3 && g.r.Intn(4) == 0:
			k := []string{"and", "or"}[g.r.Intn(2)]
			f[k] = g.list(depth+1, k == "or")
		default:
			k := genKeys[g.r.Intn(len(genKeys))]
			f[k] = g.cmp(k, depth)
		}
	}
	return f
}

func (g gen) list(depth int, nonEmpty bool) []any {
	n := g.r.Intn(4)
	if nonEmpty && n == 0 {
		n = 1
	}
	out := make([]any, n)
	for i := range out {
		out[i] = g.filter(depth)
	}
	return out
}

func (g gen) cmp(k string, depth int) any {
	switch k {
	case "priority", "estimate":
		return map[string]any{[]string{"eq", "neq", "lte", "gte"}[g.r.Intn(4)]: float64(g.r.Intn(5)), "in": []any{float64(g.r.Intn(5)), float64(g.r.Intn(5))}}
	case "title":
		return map[string]any{"containsIgnoreCase": fmt.Sprint("w", g.r.Intn(3))}
	case "due_date":
		return map[string]any{[]string{"lt", "gte"}[g.r.Intn(2)]: []string{"P1W", "-P2W", "2026-01-02"}[g.r.Intn(3)]}
	case "has_sla":
		return map[string]any{"eq": g.r.Intn(2) == 0}
	case "origin":
		return map[string]any{"in": []any{"synced", "native", "imported"}[:1+g.r.Intn(3)]}
	case "state":
		return map[string]any{"type": map[string]any{"in": []any{"started", "backlog", "started"}}}
	}
	if g.r.Intn(2) == 0 {
		return map[string]any{"in": []any{"b", "a", fmt.Sprint(g.r.Intn(3))}}
	}
	return map[string]any{[]string{"some", "none"}[g.r.Intn(2)]: map[string]any{"name": map[string]any{"eq": "x"}}}
}

// shuffle returns a deep copy with every and/or array and in/nin list in another order.
func shuffle(r *rand.Rand, v any) any {
	switch t := v.(type) {
	case map[string]any:
		out := map[string]any{}
		for k, x := range t {
			out[k] = shuffle(r, x)
		}
		return out
	case []any:
		out := make([]any, len(t))
		for i, p := range r.Perm(len(t)) {
			out[i] = shuffle(r, t[p])
		}
		return out
	}
	return v
}

var viewer = Ctx{MemberType: "internal", Has: func(string) bool { return true }}

func TestNormalizeProperties(t *testing.T) {
	for seed := int64(1); seed <= 400; seed++ {
		r := rand.New(rand.NewSource(seed))
		in := gen{r}.filter(0)
		before := string(Canonical(in))
		n := Normalize(in)
		if string(Canonical(in)) != before {
			t.Fatalf("seed %d: input mutated", seed)
		}
		if again := Normalize(n); string(Canonical(again)) != string(Canonical(n)) {
			t.Fatalf("seed %d: not idempotent\n%s\n%s", seed, Canonical(n), Canonical(again))
		}
		sh := shuffle(r, in).(map[string]any)
		if a, b := Hash(Normalize(sh)), Hash(n); a != b {
			t.Fatalf("seed %d: order dependent\n%s\n%s", seed, Canonical(Normalize(sh)), Canonical(n))
		}
		if _, probs := Validate(viewer, EntityIssue, in); len(probs) > 0 {
			t.Fatalf("seed %d: generator made an invalid filter: %v\n%s", seed, probs, before)
		}
		if _, probs := Validate(viewer, EntityIssue, n); len(probs) > 0 {
			t.Fatalf("seed %d: normal form no longer validates: %v\n%s", seed, probs, Canonical(n))
		}
	}
}

func TestNormalizeIsNotLossyOnDistinctIntents(t *testing.T) {
	a := Hash(Normalize(mustJSON(t, `{"priority":{"eq":1}}`)))
	b := Hash(Normalize(mustJSON(t, `{"priority":{"eq":2}}`)))
	c := Hash(Normalize(mustJSON(t, `{"or":[{"priority":{"eq":1}},{"title":{"eq":"x"}}]}`)))
	d := Hash(Normalize(mustJSON(t, `{"and":[{"priority":{"eq":1}},{"title":{"eq":"x"}}]}`)))
	seen := map[string]bool{}
	for _, h := range []string{a, b, c, d} {
		if seen[h] {
			t.Fatal("two different filters share a hash")
		}
		seen[h] = true
	}
}
