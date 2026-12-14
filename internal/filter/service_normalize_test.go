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

// Canonical profile (pinned here): UTF-8 as is (no \u escapes except for control characters, U+2028 and U+2029, which encoding/json
// escapes), no HTML escaping, object keys sorted by byte order, no whitespace, every number is a float64 printed by encoding/json
// (1, 1.0 and 1e0 are all `1`; 1e21 is `1e+21`; -0 is `-0`), and string text is NOT normalized (NFC differs from NFD on purpose:
// F07 4.7 keeps the user's text; value comparison does NFC at evaluation time).
func TestCanonicalProfileVectors(t *testing.T) {
	cases := []struct{ in, canon string }{
		{`{"title":{"eq":"caf\u00e9 \u65e5\u672c <b>&"}}`, `{"title":{"eq":"café 日本 <b>&"}}`},
		{`{"title":{"eq":"cafe\u0301"}}`, "{\"title\":{\"eq\":\"cafe\u0301\"}}"},
		{`{"priority":{"eq":1.0}}`, `{"priority":{"eq":1}}`},
		{`{"priority":{"eq":1e0}}`, `{"priority":{"eq":1}}`},
		{`{"priority":{"in":[1e0,1,1.0,2.50]}}`, `{"priority":{"in":[1,2.5]}}`},
		{`{"estimate":{"eq":1e21}}`, `{"estimate":{"eq":1e+21}}`},
		{`{"title":{"eq":"a\u2028b"}}`, `{"title":{"eq":"a\u2028b"}}`},
	}
	for _, c := range cases {
		got := string(Canonical(Normalize(mustJSON(t, c.in))))
		if got != c.canon {
			t.Errorf("%s:\n got %s\nwant %s", c.in, got, c.canon)
		}
	}
	nfc, nfd := mustJSON(t, `{"title":{"eq":"caf\u00e9"}}`), mustJSON(t, `{"title":{"eq":"cafe\u0301"}}`)
	if Hash(Normalize(nfc)) == Hash(Normalize(nfd)) {
		t.Error("NFC and NFD text must stay distinct in the normal form")
	}
	if Hash(Normalize(mustJSON(t, `{"priority":{"eq":1}}`))) != Hash(Normalize(mustJSON(t, `{"priority":{"eq":1e0}}`))) {
		t.Error("1 and 1e0 must hash equal")
	}
}

// Regression vector of the F07-U08 Normalize edit: an identical comparator repeated in an `and` (X AND X = X) now collapses, which
// intentionally changes the canonical hash of such filters; the hash equals the one of the plain filter.
func TestHashRedundantIdenticalComparator(t *testing.T) {
	plain := Hash(Normalize(mustJSON(t, `{"priority":{"lte":2},"title":{"eq":"a"}}`)))
	redundant := Hash(Normalize(mustJSON(t, `{"and":[{"priority":{"lte":2}},{"priority":{"lte":2,"gte":1}}],"title":{"eq":"a"}}`)))
	withRange := Hash(Normalize(mustJSON(t, `{"priority":{"lte":2,"gte":1},"title":{"eq":"a"}}`)))
	if redundant != withRange || redundant == plain {
		t.Fatalf("redundant conjunct not collapsed: %s %s", redundant, withRange)
	}
	const want = "afe27bb46c95137086332982808448bcedc22464f608bd8a67de3def93f2bca2"
	if got := Hash(Normalize(mustJSON(t, `{"and":[{"priority":{"lte":2}},{"priority":{"lte":2}}]}`))); got != Hash(Normalize(mustJSON(t, `{"priority":{"lte":2}}`))) || got != want {
		t.Fatalf("x and x: %s", got)
	}
}
