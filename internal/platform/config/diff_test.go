package config

import (
	"encoding/json"
	"testing"
)

func TestDiffIsRFC6902(t *testing.T) {
	cases := []struct{ name, from, to, want string }{
		{"equal", `{"a":1}`, `{"a":1}`, `[]`},
		{"1 and 1.0 are the same value", `{"a":1,"b":[0]}`, `{"a":1.0,"b":[-0]}`, `[]`},
		{"replace scalar", `{"a":1}`, `{"a":2}`, `[{"op":"replace","path":"/a","value":2}]`},
		{"add and remove sorted", `{"b":1,"a":1}`, `{"c":1,"a":1}`, `[{"op":"remove","path":"/b"},{"op":"add","path":"/c","value":1}]`},
		{"nested", `{"a":{"b":[1,2]}}`, `{"a":{"b":[1,3]}}`, `[{"op":"replace","path":"/a/b/1","value":3}]`},
		{"array grows", `[1]`, `[1,2,3]`, `[{"op":"add","path":"/1","value":2},{"op":"add","path":"/2","value":3}]`},
		{"array shrinks from the end", `[1,2,3]`, `[1]`, `[{"op":"remove","path":"/2"},{"op":"remove","path":"/1"}]`},
		{"pointer escapes", `{"a/b":1,"c~d":1}`, `{"a/b":2,"c~d":2}`, `[{"op":"replace","path":"/a~1b","value":2},{"op":"replace","path":"/c~0d","value":2}]`},
		{"type change", `{"a":{"x":1}}`, `{"a":[1]}`, `[{"op":"replace","path":"/a","value":[1]}]`},
		{"null is a value", `{"a":null}`, `{}`, `[{"op":"remove","path":"/a"}]`},
		{"add null keeps value", `{}`, `{"a":null}`, `[{"op":"add","path":"/a","value":null}]`},
		{"replace by null keeps value", `{"a":1}`, `{"a":null}`, `[{"op":"replace","path":"/a","value":null}]`},
		{"replace null", `{"a":null}`, `{"a":false}`, `[{"op":"replace","path":"/a","value":false}]`},
		{"array add null", `[]`, `[null]`, `[{"op":"add","path":"/0","value":null}]`},
	}
	for _, c := range cases {
		got, err := Diff(json.RawMessage(c.from), json.RawMessage(c.to))
		if err != nil || string(got) != c.want {
			t.Errorf("%s: got %s (%v), want %s", c.name, got, err, c.want)
		}
	}
}

func TestSummarize(t *testing.T) {
	p, _ := Diff(json.RawMessage(`{"a":1,"b":1,"c":[1]}`), json.RawMessage(`{"a":2,"d":1,"c":[1,2]}`))
	s := Summarize(p)
	if s.Added != 2 || s.Changed != 1 || s.Removed != 1 {
		t.Errorf("summary %+v, want 2 added 1 changed 1 removed (patch %s)", s, p)
	}
	if z := Summarize(json.RawMessage(`nope`)); z.Added+z.Changed+z.Removed != 0 {
		t.Error("an unreadable patch counts nothing")
	}
}

func TestChecksumIsSha256OfTheCanonicalForm(t *testing.T) {
	a, err := Checksum(json.RawMessage(`{"b": 2, "a": [1, 2.0]}`))
	if err != nil {
		t.Fatal(err)
	}
	b, _ := Checksum(json.RawMessage(`{"a":[1,2],"b":2}`))
	if a != b || len(a) != 64 {
		t.Errorf("key order and spacing must not change the checksum: %q %q", a, b)
	}
	if want := "68b7e88ecdcf999e2736835f0354c02ff937e5c4222e67f38d1fa2682a5c15aa"; a != want {
		t.Errorf("checksum %s, want sha256 of {\"a\":[1,2],\"b\":2} = %s", a, want)
	}
	if _, err := Checksum(json.RawMessage(`{"a":1,"a":2}`)); err == nil {
		t.Error("duplicate member names have no canonical form")
	}
}
