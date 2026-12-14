package draft

import (
	"math/big"
	"math/rand"
	"strings"
	"testing"
)

func mn(s string) string {
	n, err := normNumber(s)
	if err != nil {
		return "ERR:" + s
	}
	return n
}

func TestCanonicalNumbersAreExact(t *testing.T) {
	same := [][]string{
		{"1", "1.0", "1e0", "1E0", "10e-1", "0.1e1", "1.00"},
		{"0.1", "0.10", "1e-1", "100e-3"},
		{"0", "-0", "0.0", "-0.0", "0e5", "0e-99999"},
		{"100", "1e2", "1.0e2", "10e1"},
		{"-5", "-5.0", "-50e-1"},
		{"1e400", "10e399", "1.0e+400"},
		{"1e5", "100000", "1E+5", "1e+5", "10e4"},
	}
	for _, g := range same {
		for _, x := range g[1:] {
			if mn(g[0]) != mn(x) {
				t.Errorf("%s and %s must be equal: %s %s", g[0], x, mn(g[0]), mn(x))
			}
		}
	}
	distinct := [][2]string{
		{"9007199254740992", "9007199254740993"}, {"1", "-1"}, {"1", "10"}, {"0.1", "0.01"}, {"1e400", "1e401"},
		{"12345678901234567890123", "12345678901234567890124"}, {"1.0000000000000001", "1"}, {"1e-400", "1e-401"},
		{"1e999999999999999999999", "-1e999999999999999999999"}, {"1.1e-9223372036854775808", "11e9223372036854775807"},
		{"1e-999999999999999999999", "-1e-999999999999999999999"},
	}
	for _, p := range distinct {
		if mn(p[0]) == mn(p[1]) {
			t.Errorf("%s and %s must differ", p[0], p[1])
		}
	}
}

func TestCanonicalJSONOrderAndLossless(t *testing.T) {
	a, _ := canonicalJSON([]byte(`{"b":[1,2],"a":{"y":1.0,"x":9007199254740993}}`))
	b, _ := canonicalJSON([]byte(`{"a":{"x":9007199254740993,"y":1},"b":[1,2]}`))
	if a != b {
		t.Fatalf("%s %s", a, b)
	}
	x, _ := canonicalJSON([]byte(`{"a":[1,2]}`))
	y, _ := canonicalJSON([]byte(`{"a":[2,1]}`))
	if x == y {
		t.Fatal("arrays are ordered")
	}
}

func TestOversizeNumberRejected(t *testing.T) {
	if _, err := normNumber("1" + strings.Repeat("0", maxNumberLen)); err == nil {
		t.Fatal("too long")
	}
	if _, err := canonicalJSON([]byte(`{"a":[` + "1" + strings.Repeat("0", maxNumberLen) + `]}`)); err == nil {
		t.Fatal("nested too long")
	}
	if _, err := normNumber("1e" + strings.Repeat("9", 4000)); err != nil {
		t.Fatal("a long exponent within the bound is fine")
	}
}

// Oracle: big.Rat equality of the exact decimal values must match equality of the canonical forms.
func TestCanonMatchesExactValue(t *testing.T) {
	rnd := rand.New(rand.NewSource(7))
	gen := func() string {
		d := make([]byte, 1+rnd.Intn(4))
		for i := range d {
			d[i] = byte('0' + rnd.Intn(3))
		}
		s := string(d)
		if rnd.Intn(2) == 0 {
			s += "." + strings.Repeat("0", rnd.Intn(3)) + string(rune('0'+rnd.Intn(3)))
		}
		if rnd.Intn(2) == 0 {
			s += []string{"e", "E", "e+", "e-"}[rnd.Intn(4)] + string(rune('0'+rnd.Intn(6)))
		}
		if rnd.Intn(3) == 0 {
			s = "-" + s
		}
		return s
	}
	for i := 0; i < 4000; i++ {
		a, b := gen(), gen()
		ra, ok1 := new(big.Rat).SetString(a)
		rb, ok2 := new(big.Rat).SetString(b)
		if !ok1 || !ok2 {
			t.Fatal(a, b)
		}
		if (ra.Cmp(rb) == 0) != (mn(a) == mn(b)) {
			t.Fatalf("%s vs %s: value equal=%v canon %s %s", a, b, ra.Cmp(rb) == 0, mn(a), mn(b))
		}
	}
}
