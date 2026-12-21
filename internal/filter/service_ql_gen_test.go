package filter

import (
	"fmt"
	"math/rand"
)

// qgen builds random valid issue filters whose every comparator has a text form (lists of two or more, UUID ids on relations).
type qgen struct{ r *rand.Rand }

func (g qgen) pick(l ...string) string { return l[g.r.Intn(len(l))] }

func (g qgen) uuid() string {
	return fmt.Sprintf("%08x-0000-4000-8000-%012x", g.r.Uint32(), g.r.Uint64()&0xffffffffffff)
}

// list returns two or three distinct values: a one-element in prints as eq, which Normalize keeps apart.
func (g qgen) list(f func(i int) any) []any {
	out := make([]any, 2)
	for i := range out {
		out[i] = f(i)
	}
	return out
}

func (g qgen) filter(depth int) map[string]any {
	f := map[string]any{}
	for i, n := 0, g.r.Intn(3); i <= n; i++ {
		if depth < 3 && g.r.Intn(4) == 0 {
			k := g.pick("and", "or")
			f[k] = g.group(depth+1, k == "or")
			continue
		}
		g.field(f, depth)
	}
	return f
}

func (g qgen) group(depth int, or bool) []any {
	n := g.r.Intn(4)
	if or {
		n = 2 + g.r.Intn(2)
	}
	out := make([]any, n)
	for i := range out {
		out[i] = g.filter(depth)
	}
	return out
}

func (g qgen) word() string {
	return g.pick("w0", "w1", "Fix", "a-b", "x.y", "é", "two words", `qu"ote`, "OR", "a(b", "-neg")
}

func (g qgen) field(f map[string]any, depth int) {
	switch g.r.Intn(16) {
	case 0:
		f["priority"] = map[string]any{g.pick("lt", "lte", "gt", "gte", "neq", "eq"): float64(g.r.Intn(5))}
	case 1:
		f["priority"] = map[string]any{g.pick("in", "nin"): g.list(func(i int) any { return float64(i*2 + g.r.Intn(2)%(2-i%2)) })}
	case 2:
		f["title"] = map[string]any{g.pick("containsIgnoreCase", "notContainsIgnoreCase", "startsWith", "notEndsWith", "eqIgnoreCase"): g.word()}
	case 3:
		f["due_date"] = map[string]any{g.pick("lt", "gte"): g.pick("P1W", "-P2W", "2026-01-02", "-P1DT2H", "P0D")}
	case 4:
		f["has_sla"] = map[string]any{"eq": g.r.Intn(2) == 0}
	case 5:
		f["origin"] = map[string]any{g.pick("in", "nin"): []any{"synced", "native"}}
	case 6:
		f["assignee"] = map[string]any{"id": map[string]any{g.pick("eq", "neq"): g.pick("me", g.uuid())}}
	case 7:
		f["labels"] = map[string]any{g.pick("some", "none", "every"): map[string]any{"name": map[string]any{"eqIgnoreCase": g.word()}}}
	case 8:
		f["state"] = map[string]any{"type": map[string]any{"eq": g.pick("started", "backlog")}}
		if g.r.Intn(2) == 0 {
			f["state"] = map[string]any{"type": map[string]any{g.pick("in", "nin"): []any{"started", "backlog"}}}
		}
	case 9:
		f["search"] = map[string]any{g.pick("contains", "notContains"): g.word()}
	case 10:
		f["assignee"] = map[string]any{"null": g.r.Intn(2) == 0}
	case 12:
		f["priority"] = map[string]any{g.pick("in", "nin"): g.list(func(i int) any { return float64(i) })[:g.r.Intn(2)]}
	case 13:
		f["assignee"] = map[string]any{"eq": g.word(), g.pick("some", "none"): map[string]any{"name": map[string]any{"eq": g.word()}}}
	case 14:
		f["state"] = map[string]any{g.pick("eq", "neq", "in", "nin"): g.pick("x", "a,b")}
		if o := f["state"].(map[string]any); o["in"] != nil || o["nin"] != nil {
			for k := range o {
				o[k] = []any{o[k], "y"}
			}
		}
	case 15:
		f["assignee"] = map[string]any{g.pick("some", "none", "every"): map[string]any{}}
	default:
		f["team"] = map[string]any{g.pick("eq", "neq"): g.pick("DQ", "WEB")}
	}
}
