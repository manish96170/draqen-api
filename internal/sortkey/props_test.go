package sortkey

import (
	"errors"
	"math/rand"
	"testing"
)

func randKey(r *rand.Rand) string {
	n := r.Intn(9)
	b := make([]byte, n)
	for i := range b {
		switch r.Intn(4) {
		case 0:
			b[i] = Alphabet[r.Intn(3)]
		case 1:
			b[i] = Alphabet[len(Alphabet)-1-r.Intn(3)]
		default:
			b[i] = Alphabet[r.Intn(len(Alphabet))]
		}
	}
	for len(b) > 0 && b[len(b)-1] == '0' {
		b = b[:len(b)-1]
	}
	return string(b)
}

// checkInvariants asserts the F08 8.2 invariants for one (lo, hi, n) triple and reports whether it was accepted.
func checkInvariants(t testing.TB, lo, hi string, n int) {
	t.Helper()
	k, err := TryBetween(lo, hi)
	valid := Valid(lo) || lo == ""
	valid = valid && (Valid(hi) || hi == "")
	switch {
	case !valid:
		if !errors.Is(err, ErrAlphabet) {
			t.Fatalf("invalid bounds %q %q: %v", lo, hi, err)
		}
		return
	case hi != "" && lo >= hi:
		if !errors.Is(err, ErrOrder) {
			t.Fatalf("misordered %q %q: %v", lo, hi, err)
		}
		return
	case errors.Is(err, ErrTooLong):
		return
	case err != nil:
		t.Fatalf("Between(%q,%q): %v", lo, hi, err)
	}
	if !Valid(k) || k <= lo || (hi != "" && k >= hi) {
		t.Fatalf("Between(%q,%q) = %q breaks the invariants", lo, hi, k)
	}
	if again, _ := TryBetween(lo, hi); again != k {
		t.Fatalf("Between(%q,%q) is not deterministic", lo, hi)
	}
	keys, err := TryBetweenN(lo, hi, n)
	if err != nil {
		if errors.Is(err, ErrTooLong) {
			return
		}
		t.Fatalf("BetweenN(%q,%q,%d): %v", lo, hi, n, err)
	}
	prev := lo
	for _, x := range keys {
		if !Valid(x) || x <= prev || (hi != "" && x >= hi) {
			t.Fatalf("BetweenN(%q,%q,%d) = %v: %q out of order", lo, hi, n, keys, x)
		}
		prev = x
	}
	if len(keys) != n {
		t.Fatalf("BetweenN(%q,%q,%d) returned %d keys", lo, hi, n, len(keys))
	}
}

func TestRandomInvariants(t *testing.T) {
	r := rand.New(rand.NewSource(1)) //nolint:gosec
	for i := 0; i < 20000; i++ {
		lo, hi := randKey(r), randKey(r)
		if lo > hi && hi != "" {
			lo, hi = hi, lo
		}
		if r.Intn(10) == 0 {
			hi = ""
		}
		checkInvariants(t, lo, hi, r.Intn(40))
	}
}

func TestRepeatedInsertSameSpot(t *testing.T) {
	for _, above := range []bool{true, false} {
		lo, hi := "V", "W"
		var order []string
		for i := 0; i < 300; i++ {
			k, err := TryBetween(lo, hi)
			if err != nil {
				t.Fatal(err)
			}
			if len(k) > RebalanceLen {
				break
			}
			if above {
				hi = k
				order = append([]string{k}, order...)
			} else {
				lo = k
				order = append(order, k)
			}
		}
		for i := 1; i < len(order); i++ {
			if order[i-1] >= order[i] {
				t.Fatalf("order broken at %d: %q %q", i, order[i-1], order[i])
			}
		}
		if len(order) < 100 {
			t.Fatalf("only %d inserts before the rebalance threshold", len(order))
		}
	}
}

func TestBetweenNIdempotentAndComposable(t *testing.T) {
	a, _ := TryBetweenN("", "", 50)
	b, _ := TryBetweenN("", "", 50)
	for i := range a {
		if a[i] != b[i] {
			t.Fatal("BetweenN is not deterministic")
		}
	}
	for i := 1; i < len(a); i++ {
		if _, err := TryBetweenN(a[i-1], a[i], 7); err != nil {
			t.Fatalf("gap %d: %v", i, err)
		}
	}
}

func FuzzSortkey(f *testing.F) {
	for _, s := range [][3]string{{"", "", "3"}, {"V", "W", "5"}, {"V", "VV", "2"}, {"", "0V", "9"}, {"z", "", "4"}, {"b", "a", "1"}, {"V0", "", "1"}} {
		f.Add(s[0], s[1], int(s[2][0]-'0'))
	}
	f.Fuzz(func(t *testing.T, lo, hi string, n int) {
		if n < -2 || n > 200 {
			n %= 200
		}
		if n < 0 {
			n = -n
		}
		checkInvariants(t, lo, hi, n)
	})
}

func TestFuzzSeedLoop(t *testing.T) {
	r := rand.New(rand.NewSource(2)) //nolint:gosec
	for i := 0; i < 10000; i++ {
		lo, hi := randKey(r), randKey(r)
		if r.Intn(3) == 0 {
			lo += string(rune(r.Intn(256)))
		}
		checkInvariants(t, lo, hi, r.Intn(30))
	}
}
