package filter

import (
	"encoding/json"
	"testing"
)

func mustJSON(t testing.TB, s string) AST {
	t.Helper()
	var a AST
	if err := json.Unmarshal([]byte(s), &a); err != nil {
		t.Fatal(err)
	}
	return a
}

func TestNormalizeRules(t *testing.T) {
	cases := []struct{ name, in, want string }{
		{"empty and dropped", `{"and":[]}`, `{}`},
		{"empty object elements dropped", `{"and":[{},{"priority":{"eq":1}}]}`, `{"priority":{"eq":1}}`},
		{"single and unwrapped", `{"and":[{"priority":{"eq":1}}]}`, `{"priority":{"eq":1}}`},
		{"single or unwrapped", `{"or":[{"priority":{"eq":1}}]}`, `{"priority":{"eq":1}}`},
		{"or with empty element is true", `{"or":[{},{"priority":{"eq":1}}]}`, `{}`},
		{"empty or is kept (false)", `{"or":[]}`, `{"or":[]}`},
		{"nested and flattened", `{"and":[{"and":[{"priority":{"eq":1}},{"title":{"eq":"x"}}]},{"team":{"eq":"DQ"}}]}`,
			`{"priority":{"eq":1},"team":{"eq":"DQ"},"title":{"eq":"x"}}`},
		{"same field merged", `{"and":[{"priority":{"lte":2}},{"priority":{"neq":0}}]}`, `{"priority":{"lte":2,"neq":0}}`},
		{"clashing operators stay in and", `{"and":[{"priority":{"eq":1}},{"priority":{"eq":2}}]}`,
			`{"and":[{"priority":{"eq":2}}],"priority":{"eq":1}}`},
		{"some unwrapped", `{"labels":{"some":{"name":{"eq":"a"}}}}`, `{"labels":{"name":{"eq":"a"}}}`},
		{"some empty kept", `{"labels":{"some":{}}}`, `{"labels":{"some":{}}}`},
		{"every kept", `{"labels":{"every":{"name":{"eq":"a"}}}}`, `{"labels":{"every":{"name":{"eq":"a"}}}}`},
		{"id list sorted deduped", `{"assignee":{"in":["b","a","b"]}}`, `{"assignee":{"in":["a","b"]}}`},
		{"number list numeric", `{"priority":{"in":[10,9,2,2]}}`, `{"priority":{"in":[2,9,10]}}`},
		{"empty list kept", `{"assignee":{"in":[]}}`, `{"assignee":{"in":[]}}`},
		{"me not resolved", `{"assignee":{"eq":"me"},"due_date":{"lte":"P1W"}}`, `{"assignee":{"eq":"me"},"due_date":{"lte":"P1W"}}`},
		{"or elements sorted deduped", `{"or":[{"title":{"eq":"b"}},{"title":{"eq":"a"}},{"title":{"eq":"b"}}]}`,
			`{"or":[{"title":{"eq":"a"}},{"title":{"eq":"b"}}]}`},
		{"or flattened", `{"or":[{"or":[{"title":{"eq":"a"}},{"title":{"eq":"b"}}]},{"title":{"eq":"c"}}]}`,
			`{"or":[{"title":{"eq":"a"}},{"title":{"eq":"b"}},{"title":{"eq":"c"}}]}`},
	}
	for _, c := range cases {
		got := string(Canonical(Normalize(mustJSON(t, c.in))))
		if want := string(Canonical(mustJSON(t, c.want))); got != want {
			t.Errorf("%s:\n got %s\nwant %s", c.name, got, want)
		}
	}
}

func TestNormalizeDoesNotMutateInput(t *testing.T) {
	in := mustJSON(t, `{"and":[{"assignee":{"in":["b","a"]}},{"and":[{"priority":{"lte":2}}]}]}`)
	before := string(Canonical(in))
	Normalize(in)
	if after := string(Canonical(in)); after != before {
		t.Fatalf("input mutated: %s -> %s", before, after)
	}
}

func TestHashGoldenVectors(t *testing.T) {
	cases := []struct{ in, hash string }{
		{`{}`, "44136fa355b3678a1146ad16f7e8649e94fb4fc21fe77e8310c060f61caaff8a"},
		{`{"priority":{"eq":1}}`, "9248b9d5023a741b8b856545354c60b86fcdad88f3893a7fa3a4ac9e2010cfe5"},
		{`{"and":[{"priority":{"neq":0}},{"priority":{"lte":2}}]}`, "9e57167d08847dd8440452dd761ad990d4fa9e0812edfe5120c6e598a00168e9"},
		{`{"or":[{"title":{"eq":"b"}},{"title":{"eq":"a"}}],"assignee":{"in":["b","a","a"]}}`, "34e1ffb60915497259bafa50f13d4dadc0e0aaca46696c0d828d3530c9d1fe06"},
	}
	for _, c := range cases {
		if got := Hash(Normalize(mustJSON(t, c.in))); got != c.hash {
			t.Errorf("%s: %s", c.in, got)
		}
	}
	a := Hash(Normalize(mustJSON(t, `{"and":[{"priority":{"neq":0}},{"priority":{"lte":2}}]}`)))
	b := Hash(Normalize(mustJSON(t, `{"priority":{"lte":2,"neq":0}}`)))
	if a != b {
		t.Fatalf("equal intents hash differently: %s %s", a, b)
	}
}
