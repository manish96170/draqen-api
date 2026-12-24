package filter

import (
	"testing"
)

func TestEvaluateComparators(t *testing.T) {
	cases := []tc{
		{"num eq", cmp("priority", "eq", 2.0), Snapshot{"priority": 2}, TriTrue},
		{"num eq miss", cmp("priority", "eq", 2.0), Snapshot{"priority": 3}, TriFalse},
		{"num null eq", cmp("estimate", "eq", 2.0), Snapshot{"estimate": nil}, TriFalse},
		{"num null neq", cmp("estimate", "neq", 2.0), Snapshot{"estimate": nil}, TriTrue},
		{"num null gt", cmp("estimate", "gt", 2.0), Snapshot{"estimate": nil}, TriFalse},
		{"num null nin", cmp("estimate", "nin", []any{2.0}), Snapshot{"estimate": nil}, TriTrue},
		{"num gte", cmp("estimate", "gte", 2.0), Snapshot{"estimate": 2.0}, TriTrue},
		{"num lt", cmp("estimate", "lt", 2.0), Snapshot{"estimate": 2.0}, TriFalse},
		{"num in empty", cmp("priority", "in", []any{}), Snapshot{"priority": 1}, TriFalse},
		{"num nin empty", cmp("priority", "nin", []any{}), Snapshot{"priority": 1}, TriTrue},
		{"num nin empty on null", cmp("estimate", "nin", []any{}), Snapshot{"estimate": nil}, TriTrue},
		{"absent is unknown", cmp("priority", "eq", 1.0), Snapshot{}, TriUnknown},
		{"null true on null", cmp("estimate", "null", true), Snapshot{"estimate": nil}, TriTrue},
		{"null false on value", cmp("estimate", "null", false), Snapshot{"estimate": 1}, TriTrue},
		{"bool eq", cmp("has_sla", "eq", true), Snapshot{"has_sla": true}, TriTrue},
		{"bool neq null", cmp("has_sla", "neq", true), Snapshot{"has_sla": nil}, TriTrue},
		{"enum in", cmp("origin", "in", []any{"native", "synced"}), Snapshot{"origin": "synced"}, TriTrue},
		{"enum nin", cmp("origin", "nin", []any{"native"}), Snapshot{"origin": "native"}, TriFalse},
		{"str eq case sensitive", cmp("title", "eq", "a"), Snapshot{"title": "A"}, TriFalse},
		{"str eqci", cmp("title", "eqIgnoreCase", "a"), Snapshot{"title": "A"}, TriTrue},
		{"str starts", cmp("origin_source", "startsWith", "ab"), Snapshot{"origin_source": "abc"}, TriTrue},
		{"str starts case", cmp("origin_source", "startsWith", "AB"), Snapshot{"origin_source": "abc"}, TriFalse},
		{"str ends", cmp("origin_source", "endsWith", "bc"), Snapshot{"origin_source": "abc"}, TriTrue},
		{"str notends null", cmp("origin_source", "notEndsWith", "bc"), Snapshot{"origin_source": nil}, TriTrue},
		{"str contains case", cmp("origin_source", "contains", "B"), Snapshot{"origin_source": "abc"}, TriFalse},
		{"title contains is ci", cmp("title", "contains", "B"), Snapshot{"title": "abc"}, TriTrue},
		{"title notContains is ci", cmp("title", "notContains", "B"), Snapshot{"title": "abc"}, TriFalse},
		{"desc contains unknown", cmp("description", "contains", "x"), Snapshot{"description": "x"}, TriUnknown},
		{"wildcard literal", cmp("origin_source", "contains", "%"), Snapshot{"origin_source": "abc"}, TriFalse},
		{"date eq today", cmp("due_date", "eq", "P0D"), Snapshot{"due_date": "2026-12-25"}, TriTrue},
		{"date lt", cmp("due_date", "lt", "P0D"), Snapshot{"due_date": "2026-12-24"}, TriTrue},
		{"date null gte", cmp("due_date", "gte", "P0D"), Snapshot{"due_date": nil}, TriFalse},
		{"datetime eq day", cmp("created_at", "eq", "P0D"), Snapshot{"created_at": "2026-12-24T20:00:00Z"}, TriTrue},
		{"datetime eq day miss", cmp("created_at", "eq", "P0D"), Snapshot{"created_at": "2026-12-24T10:00:00Z"}, TriFalse},
		{"datetime neq day", cmp("created_at", "neq", "P0D"), Snapshot{"created_at": "2026-12-24T10:00:00Z"}, TriTrue},
		{"datetime gt instant", cmp("created_at", "gt", "-PT1H"), Snapshot{"created_at": evNow}, TriTrue},
		{"datetime time.Time", cmp("created_at", "lt", "2027-01-01T00:00:00Z"), Snapshot{"created_at": evNow}, TriTrue},
		{"remote field unknown", cmp("demand.revenue", "gt", 1.0), Snapshot{"demand.revenue": 5}, TriUnknown},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			ec := evCtx()
			ec.Access.Has = func(string) bool { return true }
			got, err := evalTri(t, ec, c.ast, c.row)
			if err != nil || got != c.want {
				t.Fatalf("got %v, %v want %v", got, err, c.want)
			}
		})
	}
}

func TestEvaluateUnicodeFolding(t *testing.T) {
	for _, c := range []struct {
		have, op, want string
		res            Tri
	}{
		{"STRASSE", "containsIgnoreCase", "straße", TriTrue},
		{"Straße", "eqIgnoreCase", "STRASSE", TriTrue},
		{"e\u0301cole", "eq", "\u00e9cole", TriTrue},
		{"e\u0301cole", "eqIgnoreCase", "\u00c9COLE", TriTrue},
		{"I", "eqIgnoreCase", "ı", TriFalse},
		{"İ", "eqIgnoreCase", "i", TriFalse},
		{"ǅ", "eqIgnoreCase", "ǆ", TriTrue},
		{"abc", "eqIgnoreCase", "ABC", TriTrue},
		{"\U0001F600x", "containsIgnoreCase", "X", TriTrue},
		{"e\u0301", "eq", "e", TriFalse},
	} {
		mustTri(t, cmp("origin_source", c.op, c.want), Snapshot{"origin_source": c.have}, c.res)
	}
}

func TestEvaluateRelativeDates(t *testing.T) {
	for _, c := range []struct {
		op, v, day string
		want       Tri
	}{
		{"eq", "P0D", "2026-12-25", TriTrue}, {"eq", "-P1D", "2026-12-24", TriTrue}, {"gt", "P1W", "2027-01-02", TriTrue}, {"gt", "P1W", "2027-01-01", TriFalse},
		{"gte", "P1W", "2027-01-01", TriTrue}, {"lt", "P1M", "2027-01-24", TriTrue}, {"lte", "-P1Y", "2025-12-25", TriTrue},
		{"lt", "2026-12-25", "2026-12-24", TriTrue},
	} {
		mustTri(t, cmp("due_date", c.op, c.v), Snapshot{"due_date": c.day}, c.want)
	}
	if _, err := evalTri(t, evCtx(), cmp("due_date", "eq", "P200Y"), Snapshot{"due_date": "2026-12-25"}); err == nil {
		t.Fatal("expected an error")
	}
}
