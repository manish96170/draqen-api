package customers

import (
	"errors"
	"math"
	"math/big"
	"math/rand"
	"testing"
)

// The property: Convert equals the exact big.Rat quotient rounded half up, for random amounts, currencies and rates.
func TestConvertMatchesExactRationalArithmetic(t *testing.T) {
	rng := rand.New(rand.NewSource(14))
	ccys := []string{"USD", "JPY", "KWD", "EUR", "CLF", "BHD", "KRW"}
	for i := 0; i < 5000; i++ {
		from, base := ccys[rng.Intn(len(ccys))], ccys[rng.Intn(len(ccys))]
		if from == base {
			continue
		}
		units := rng.Int63n(1e12) + 1
		r := Rate{units: big.NewInt(units)}
		tb := Table{Base: base, Rates: map[string]Rate{from: r}}
		cents := rng.Int63n(1 << 50)
		got, err := tb.Convert(cents, from)
		ef, _ := Exponent(from)
		eb, _ := Exponent(base)
		// exact = cents * 10^eb / (10^ef * units/1e8)
		num := new(big.Int).Mul(big.NewInt(cents), pow10(eb))
		num.Mul(num, rateOne)
		den := new(big.Int).Mul(pow10(ef), big.NewInt(units))
		want := new(big.Int).Div(new(big.Int).Add(new(big.Int).Lsh(num, 1), den), new(big.Int).Lsh(den, 1))
		if !want.IsInt64() {
			if !errors.Is(err, ErrOverflow) {
				t.Fatalf("expected overflow, got %v", err)
			}
			continue
		}
		if err != nil || got != want.Int64() {
			t.Fatalf("%d %s->%s rate %d: %d %v want %s", cents, from, base, units, got, err, want)
		}
	}
}

func TestConvertIdentityForEveryAmount(t *testing.T) {
	tb := mustTable(t, "KWD", map[string]string{"USD": "3"}, "")
	for _, c := range []int64{0, 1, 999, math.MaxInt64} {
		if got, err := tb.Convert(c, "KWD"); err != nil || got != c {
			t.Errorf("%d: %d %v", c, got, err)
		}
	}
}

func TestParseRate(t *testing.T) {
	for in, want := range map[string]string{"1": "1", "0.92": "0.92", "0.920": "0.92", "151.5": "151.5", "0.00000001": "0.00000001", "100": "100", "007": "7"} {
		r, ok := ParseRate(in)
		if !ok || r.String() != want {
			t.Errorf("%q: %q %v, want %q", in, r.String(), ok, want)
		}
	}
	for _, bad := range []string{"", "0", "0.0", "0.000000000", "-1", "+1", "1e3", "1E-2", "0.123456789", ".5", "5.", "NaN", "Inf", "1,5", " 1", "0x10", "123456789012345678901"} {
		if _, ok := ParseRate(bad); ok {
			t.Errorf("%q accepted", bad)
		}
	}
}

func TestConvertRateEightDecimalsAndHugeValues(t *testing.T) {
	tb := mustTable(t, "USD", map[string]string{"EUR": "0.00000001", "XAF": "99999999.99999999", "GBP": "1"}, "")
	if got, err := tb.Convert(1, "GBP"); err != nil || got != 1 {
		t.Fatalf("rate 1: %d %v", got, err)
	}
	// 1 EUR cent / 1e-8 = 1e8 cents: exact with the 8-decimal rate.
	if got, err := tb.Convert(1, "EUR"); err != nil || got != 100_000_000 {
		t.Fatalf("8 decimals: %d %v", got, err)
	}
	if got, err := tb.Convert(math.MaxInt64, "GBP"); err != nil || got != math.MaxInt64 {
		t.Fatalf("max: %d %v", got, err)
	}
	if got, err := tb.Convert(math.MaxInt64, "XAF"); err != nil || got < 0 { // 9.2e18 cents of XAF (exp 0) to cents of USD: still fits
		t.Fatalf("max XAF: %d %v", got, err)
	}
	if _, err := tb.Convert(math.MaxInt64, "EUR"); !errors.Is(err, ErrOverflow) {
		t.Fatalf("overflow: %v", err)
	}
	if _, err := tb.Convert(math.MaxInt64, "ZZZ"); !errors.Is(err, ErrNoRate) {
		t.Fatalf("no rate: %v", err)
	}
}
