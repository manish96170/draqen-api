package config

import (
	"errors"
	"testing"
)

func TestCanonicalForm(t *testing.T) {
	cases := []struct{ in, want string }{
		{`{"b": 1, "a": [true, null, 2.50]}`, `{"a":[true,null,2.5],"b":1}`},
		{`[1.0, 1e0, -0, 0.0, 1E+2, 100]`, `[1,1,0,0,100,100]`},
		{`[1e30, 1e21, 1e20, 123456789012345680000, 123456789012345683968]`, `[1e+30,1e+21,100000000000000000000,123456789012345680000,123456789012345683968e+0]`},
		{`[0.000001, 0.0000001, 1.5e-7, 5e-324]`, `[0.000001,1e-7,1.5e-7,5e-324]`},
		{`[9007199254740993, -9007199254740993, 12345678901234567890123]`, `[9007199254740993e+0,-9007199254740993e+0,12345678901234567890123e+0]`},
		{`[0.1, 0.30000000000000004, 3.0000000000000000001]`, `[0.1,0.30000000000000004,30000000000000000001e-19]`},
		{`{"\u00e9":1,"z":2,"\ud83d\ude00":3,"\uff5e":4}`, `{"z":2,"é":1,"😀":3,"～":4}`},
		{`"\u0001\n\"\\\u007f"`, "\"\\u0001\\n\\\"\\\\\x7f\""},
	}
	for _, c := range cases {
		got, _, err := Canonical([]byte(c.in))
		if err != nil || string(got) != c.want {
			t.Errorf("%s: got %s (%v), want %s", c.in, got, err, c.want)
		}
	}
}

func TestCanonicalRefusesWhatJsonbRefuses(t *testing.T) {
	for _, in := range []string{
		`{"a":1,"a":2}`, `"\u0000"`, `"\ud800"`, `"\udc00"`, `"\ud800x"`, `"\ud800\u0041"`, "\"\xff\"", `[1e999]`, `[1e500]`, `[1e-500]`, `{"a":1} 2`, `{`, ``,
	} {
		if _, _, err := Canonical([]byte(in)); !errors.Is(err, ErrBadDocument) {
			t.Errorf("%q accepted or wrong error: %v", in, err)
		}
	}
}

func TestCanonicalCountsWhatJsonbAddsToTheText(t *testing.T) {
	_, extra, err := Canonical([]byte(`{"a":[1,2],"b":"x:y,z"}`))
	if err != nil || extra != 4 { // after "a":, 1,, "b": and the comma between members; the ':' and ',' inside the string do not count
		t.Errorf("extra %d %v, want 4", extra, err)
	}
}
