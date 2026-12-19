package draft

import "testing"

func key(t *testing.T, s string) string {
	t.Helper()
	k, err := canonicalJSON([]byte(s))
	if err != nil {
		t.Fatal(err)
	}
	return k
}

func TestLexicalFormIsPreserved(t *testing.T) {
	for _, p := range [][2]string{{"1", "1.0"}, {"1", "1e0"}, {"100", "1e2"}, {"1.0", "1e0"}, {"0", "-0"},
		{"9007199254740992", "9007199254740993"}, {"1e999999999999999999999", "-1e999999999999999999999"}, {"1e5", "1E+5"}} {
		if key(t, `{"n":`+p[0]+`}`) == key(t, `{"n":`+p[1]+`}`) {
			t.Errorf("%s and %s must be distinct keys", p[0], p[1])
		}
	}
	if key(t, `{"n":1.0}`) != key(t, `{ "n" : 1.0 }`) {
		t.Fatal("identical text, other whitespace, is the same key")
	}
}

func TestKeyOrderArraysNestingDuplicates(t *testing.T) {
	if key(t, `{"b":[1,2],"a":{"y":1.0,"x":9007199254740993}}`) != key(t, `{"a":{"x":9007199254740993,"y":1.0},"b":[1,2]}`) {
		t.Fatal("member order is irrelevant, nested too")
	}
	if key(t, `{"a":[1,2]}`) == key(t, `{"a":[2,1]}`) {
		t.Fatal("arrays are ordered")
	}
	if key(t, `{"a":1,"a":2}`) != key(t, `{"a":2}`) {
		t.Fatal("duplicate member: last wins, like the decoder")
	}
}
