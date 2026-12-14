package draft

import "testing"

func TestCanonicalNumbersAreExact(t *testing.T) {
	same := [][]string{
		{"1", "1.0", "1e0", "1E0", "10e-1", "0.1e1", "1.00"},
		{"0.1", "0.10", "1e-1", "100e-3"},
		{"0", "-0", "0.0", "-0.0", "0e5", "0e-99999"},
		{"100", "1e2", "1.0e2", "10e1"},
		{"-5", "-5.0", "-50e-1"},
		{"1e400", "10e399", "1.0e+400"},
	}
	for _, g := range same {
		for _, x := range g[1:] {
			if normNumber(g[0]) != normNumber(x) {
				t.Errorf("%s and %s must be equal: %s %s", g[0], x, normNumber(g[0]), normNumber(x))
			}
		}
	}
	distinct := [][2]string{
		{"9007199254740992", "9007199254740993"}, {"1", "-1"}, {"1", "10"}, {"0.1", "0.01"}, {"1e400", "1e401"},
		{"12345678901234567890123", "12345678901234567890124"}, {"1.0000000000000001", "1"}, {"1e-400", "1e-401"},
	}
	for _, p := range distinct {
		if normNumber(p[0]) == normNumber(p[1]) {
			t.Errorf("%s and %s must differ", p[0], p[1])
		}
	}
}

func TestCanonicalJSONOrderAndLossless(t *testing.T) {
	a := canonicalJSON([]byte(`{"b":[1,2],"a":{"y":1.0,"x":9007199254740993}}`))
	b := canonicalJSON([]byte(`{"a":{"x":9007199254740993,"y":1},"b":[1,2]}`))
	if a != b {
		t.Fatalf("%s %s", a, b)
	}
	if canonicalJSON([]byte(`{"a":[1,2]}`)) == canonicalJSON([]byte(`{"a":[2,1]}`)) {
		t.Fatal("arrays are ordered")
	}
}
