package config

import (
	"encoding/json"
	"reflect"
	"testing"
)

func merged(t *testing.T, base, live, draft string) (string, []string) {
	t.Helper()
	var b, l, d any
	b = absent{}
	var err error
	if base != "" {
		if b, err = decode(json.RawMessage(base)); err != nil {
			t.Fatal(err)
		}
	}
	if l, err = decode(json.RawMessage(live)); err != nil {
		t.Fatal(err)
	}
	if d, err = decode(json.RawMessage(draft)); err != nil {
		t.Fatal(err)
	}
	cs := []Conflict{}
	out, err := json.Marshal(merge3("", b, l, d, &cs))
	if err != nil {
		t.Fatal(err)
	}
	ptrs := []string{}
	for _, c := range cs {
		ptrs = append(ptrs, c.Pointer)
	}
	return string(out), ptrs
}

func TestMerge3(t *testing.T) {
	cases := []struct {
		name, base, live, draft, want string
		conflicts                     []string
	}{
		{"draft only changed", `{"a":1,"b":1}`, `{"a":1,"b":1}`, `{"a":2,"b":1}`, `{"a":2,"b":1}`, []string{}},
		{"live only changed", `{"a":1,"b":1}`, `{"a":1,"b":7}`, `{"a":1,"b":1}`, `{"a":1,"b":7}`, []string{}},
		{"disjoint changes merge", `{"a":1,"b":1}`, `{"a":1,"b":7}`, `{"a":2,"b":1}`, `{"a":2,"b":7}`, []string{}},
		{"same change on both sides", `{"a":1}`, `{"a":2}`, `{"a":2}`, `{"a":2}`, []string{}},
		{"conflict keeps the draft and names the pointer", `{"a":1}`, `{"a":2}`, `{"a":3}`, `{"a":3}`, []string{"/a"}},
		{"nested conflict pointer is escaped", `{"x/y":{"k":1}}`, `{"x/y":{"k":2}}`, `{"x/y":{"k":3}}`, `{"x/y":{"k":3}}`, []string{"/x~1y/k"}},
		{"draft removes what live left alone", `{"a":1,"b":1}`, `{"a":1,"b":1}`, `{"a":1}`, `{"a":1}`, []string{}},
		{"live removes what draft left alone", `{"a":1,"b":1}`, `{"a":1}`, `{"a":1,"b":1}`, `{"a":1}`, []string{}},
		{"edit against removal conflicts", `{"a":1,"b":1}`, `{"a":1}`, `{"a":1,"b":2}`, `{"a":1,"b":2}`, []string{"/b"}},
		{"arrays both sides changed are one value", `[1,2]`, `[1,5]`, `[9,2]`, `[9,2]`, []string{""}},
		{"arrays of different length are one value", `[1,2]`, `[1,2,3]`, `[0,2]`, `[0,2]`, []string{""}},
		{"a reorder in live and an edit in draft conflict", `[{"id":"a","v":false},{"id":"b","v":false}]`, `[{"id":"b","v":false},{"id":"a","v":false}]`,
			`[{"id":"a","v":true},{"id":"b","v":false}]`, `[{"id":"a","v":true},{"id":"b","v":false}]`, []string{""}},
		{"array changed by one side only is taken whole", `[1,2]`, `[2,1]`, `[1,2]`, `[2,1]`, []string{}},
		{"array inside an object conflicts at its own pointer", `{"l":[1,2],"x":1}`, `{"l":[2,1],"x":2}`, `{"l":[1,3],"x":1}`, `{"l":[1,3],"x":2}`, []string{"/l"}},
		{"scalar became object on both sides conflicts", `{"a":1}`, `{"a":{"x":1}}`, `{"a":{"y":2}}`, `{"a":{"y":2}}`, []string{"/a"}},
		{"absent on both sides, added differently, conflicts", `{}`, `{"a":{"x":1}}`, `{"a":{"y":2}}`, `{"a":{"y":2}}`, []string{"/a"}},
		{"object became scalar in live, edited in draft", `{"a":{"x":1}}`, `{"a":5}`, `{"a":{"x":2}}`, `{"a":{"x":2}}`, []string{"/a"}},
		{"draft deletes what live edited", `{"a":{"x":1},"b":1}`, `{"a":{"x":2},"b":1}`, `{"b":1}`, `{"b":1}`, []string{"/a"}},
		{"live deletes what draft edited", `{"a":{"x":1},"b":1}`, `{"b":1}`, `{"a":{"x":2},"b":1}`, `{"a":{"x":2},"b":1}`, []string{"/a"}},
		{"1 and 1.0 are the same value", `{"a":1}`, `{"a":2}`, `{"a":1.0}`, `{"a":2}`, []string{}},
		{"-0 and 0 are the same value", `{"a":0}`, `{"a":5}`, `{"a":-0}`, `{"a":5}`, []string{}},
		{"1e0 against 1 on the live side", `{"a":1}`, `{"a":1e0}`, `{"a":3}`, `{"a":3}`, []string{}},
		{"both delete", `{"a":1,"b":1}`, `{"b":1}`, `{"b":1}`, `{"b":1}`, []string{}},
		{"null is a value, not a deletion", `{"a":1}`, `{"a":null}`, `{"a":2}`, `{"a":2}`, []string{"/a"}},
	}
	for _, c := range cases {
		got, ptrs := merged(t, c.base, c.live, c.draft)
		if got != c.want || !reflect.DeepEqual(ptrs, c.conflicts) {
			t.Errorf("%s: got %s %v, want %s %v", c.name, got, ptrs, c.want, c.conflicts)
		}
	}
}
