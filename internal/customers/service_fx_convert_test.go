package customers

import (
	"errors"
	"testing"
)

func mustTable(t *testing.T, base string, rates map[string]string, asOf string) Table {
	t.Helper()
	tb := Table{Base: base, Rates: map[string]Rate{}, AsOf: asOf}
	for c, r := range rates {
		v, ok := ParseRate(r)
		if !ok {
			t.Fatalf("rate %q", r)
		}
		tb.Rates[c] = v
	}
	return tb
}

func TestExponentTable(t *testing.T) {
	for code, want := range map[string]int{"USD": 2, "EUR": 2, "JPY": 0, "KRW": 0, "KWD": 3, "BHD": 3, "JOD": 3, "OMR": 3, "TND": 3, "CLF": 4, "GBP": 2} {
		if got, ok := Exponent(code); !ok || got != want {
			t.Errorf("%s: %d %v, want %d", code, got, ok, want)
		}
	}
	for _, bad := range []string{"", "usd", "ZZZ", "US", "USDD"} {
		if _, ok := Exponent(bad); ok {
			t.Errorf("%q has an exponent", bad)
		}
	}
}

func TestExponentCoversEveryCurrencyTheValidatorAccepts(t *testing.T) {
	n := 0
	for a := 'A'; a <= 'Z'; a++ {
		for b := 'A'; b <= 'Z'; b++ {
			for c := 'A'; c <= 'Z'; c++ {
				code := string([]rune{a, b, c})
				if !KnownCurrency(code) {
					continue
				}
				n++
				if e, ok := Exponent(code); !ok || e < 0 || e > 4 {
					t.Fatalf("%s: %d %v", code, e, ok)
				}
			}
		}
	}
	if n < 100 {
		t.Fatalf("only %d known currencies", n)
	}
}

func TestConvertUSDJPYKWD(t *testing.T) {
	tb := mustTable(t, "USD", map[string]string{"JPY": "150", "KWD": "0.3", "EUR": "0.92"}, "2026-11-01")
	for _, c := range []struct {
		name  string
		cents int64
		from  string
		want  int64
	}{
		{"identity", 123456, "USD", 123456},
		{"JPY 15000 yen = 100 USD", 15000, "JPY", 10000},
		{"JPY 1 yen = 0.00666 USD = 1 cent", 1, "JPY", 1},
		{"KWD 0.300 = 1 USD", 300, "KWD", 100},
		{"KWD 1.000 = 3.33 USD", 1000, "KWD", 333},
		{"EUR 92.00 = 100 USD", 9200, "EUR", 10000},
	} {
		if got, err := tb.Convert(c.cents, c.from); err != nil || got != c.want {
			t.Errorf("%s: %d %v, want %d", c.name, got, err, c.want)
		}
	}
	jb := mustTable(t, "JPY", map[string]string{"USD": "0.00666667", "KWD": "0.002"}, "2026-11-01")
	if got, err := jb.Convert(10000, "USD"); err != nil || got != 15000 { // 100.00 USD / 0.00666667 = 14999.9..
		t.Errorf("USD to JPY base: %d %v", got, err)
	}
	if got, err := jb.Convert(1500, "KWD"); err != nil || got != 750 { // 1.500 KWD / 0.002 = 750 JPY
		t.Errorf("KWD to JPY base: %d %v", got, err)
	}
	kb := mustTable(t, "KWD", map[string]string{"USD": "3.3333"}, "")
	if got, err := kb.Convert(10000, "USD"); err != nil || got != 30000 { // 100 / 3.3333 = 30.0003 KWD = 30000 fils
		t.Errorf("USD to KWD base: %d %v", got, err)
	}
}

func TestConvertHalfUpAtTheBoundary(t *testing.T) {
	tb := mustTable(t, "USD", map[string]string{"EUR": "2", "JPY": "2"}, "")
	for _, c := range []struct {
		cents int64
		from  string
		want  int64
	}{
		{1, "EUR", 1}, // 0.5 cent rounds up to 1
		{3, "EUR", 2}, // 1.5 -> 2
		{5, "EUR", 3}, // 2.5 -> 3 (not banker's 2)
		{0, "EUR", 0},
		{1, "JPY", 100 / 2}, // 1 yen = 0.5 USD = 50 cents, exact
	} {
		if got, err := tb.Convert(c.cents, c.from); err != nil || got != c.want {
			t.Errorf("%d %s: %d %v, want %d", c.cents, c.from, got, err, c.want)
		}
	}
	just := mustTable(t, "USD", map[string]string{"EUR": "3"}, "")
	if got, _ := just.Convert(1, "EUR"); got != 0 { // 0.333 rounds down
		t.Errorf("0.33 -> %d", got)
	}
	if got, _ := just.Convert(2, "EUR"); got != 1 { // 0.666 rounds up
		t.Errorf("0.67 -> %d", got)
	}
}

func TestConvertNegativeIsSymmetric(t *testing.T) {
	// ARR is never negative (RULE-3 refuses it); the conversion still rounds half away from zero so it is symmetric.
	tb := mustTable(t, "USD", map[string]string{"EUR": "2"}, "")
	for _, c := range []int64{1, 3, 5, 99, 123457} {
		p, _ := tb.Convert(c, "EUR")
		n, err := tb.Convert(-c, "EUR")
		if err != nil || n != -p {
			t.Errorf("%d: %d vs %d (%v)", c, n, p, err)
		}
	}
}

func TestConvertMissingRateAndUnknownCodes(t *testing.T) {
	tb := mustTable(t, "USD", map[string]string{"EUR": "0.9"}, "")
	if _, err := tb.Convert(100, "GBP"); !errors.Is(err, ErrNoRate) {
		t.Fatalf("%v", err)
	}
	if _, err := (Table{Base: "USD"}).Convert(100, "EUR"); !errors.Is(err, ErrNoRate) {
		t.Fatalf("empty table: %v", err)
	}
}
