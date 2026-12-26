package sortkey

import (
	"errors"
	"strings"
	"testing"
)

func TestDocVectors(t *testing.T) {
	for _, c := range [][3]string{{"", "", "V"}, {"V", "", "k"}, {"", "V", "F"}, {"V", "W", "VV"}, {"V", "VV", "VF"}, {"", "0V", "0F"}} {
		if got := Between(c[0], c[1]); got != c[2] {
			t.Errorf("Between(%q,%q) = %q want %q", c[0], c[1], got, c[2])
		}
	}
	if got := strings.Join(BetweenN("", "", 3), ","); got != "F,V,k" {
		t.Errorf("BetweenN 3 = %s", got)
	}
}

func panicErr(f func()) (err error) {
	defer func() {
		if r := recover(); r != nil {
			err, _ = r.(error)
		}
	}()
	f()
	return nil
}

func TestPanickingForms(t *testing.T) {
	for _, c := range []struct {
		f    func()
		want error
	}{
		{func() { Between("b", "a") }, ErrOrder},
		{func() { Between("V0", "") }, ErrAlphabet},
		{func() { BetweenN("b", "a", 2) }, ErrOrder},
		{func() { BetweenN("", "", -1) }, ErrCount},
		{func() { BetweenN("", "", MaxN+1) }, ErrCount},
	} {
		if err := panicErr(c.f); !errors.Is(err, c.want) {
			t.Errorf("panic value %v, want %v", err, c.want)
		}
	}
	if len(BetweenN("", "", 0)) != 0 || Between("", "") == "" {
		t.Fatal("valid input must not yield an empty result")
	}
}

func TestTryNeverEmptyWithoutError(t *testing.T) {
	for _, c := range loadVectors(t).Between {
		k, err := TryBetween(c.Lo, c.Hi)
		if (err == nil) != (k != "") || (err != nil && k != "") {
			t.Errorf("TryBetween(%q,%q) = %q,%v", c.Lo, c.Hi, k, err)
		}
	}
	for _, c := range loadVectors(t).BetweenN {
		k, err := TryBetweenN(c.Lo, c.Hi, c.N)
		if err != nil && k != nil || err == nil && k == nil {
			t.Errorf("TryBetweenN(%q,%q,%d) = %v,%v", c.Lo, c.Hi, c.N, k, err)
		}
	}
}

func TestSameNeighbourGrowth(t *testing.T) {
	v := loadVectors(t)
	hi, rebalanceAt := "W", -1
	for i := 0; i < 1000; i++ {
		k, err := TryBetween("V", hi)
		if err != nil {
			if !errors.Is(err, ErrTooLong) || i != v.TooLong.FirstAt {
				t.Fatalf("insert %d: %v (vectors say %d)", i, err, v.TooLong.FirstAt)
			}
			if rebalanceAt < 0 {
				t.Fatal("rebalance threshold never crossed before ErrTooLong")
			}
			return
		}
		if NeedsRebalance(k) && rebalanceAt < 0 {
			rebalanceAt = i
		}
		hi = k
	}
	t.Fatal("expected ErrTooLong")
}

func TestHostileInputIsBounded(t *testing.T) {
	big := strings.Repeat("V", 1<<20)
	if _, err := TryBetween(big, ""); !errors.Is(err, ErrAlphabet) {
		t.Fatalf("1 MB lo: %v", err)
	}
	if _, err := TryBetweenN("", big, 5); !errors.Is(err, ErrAlphabet) {
		t.Fatalf("1 MB hi: %v", err)
	}
	if Valid(big) {
		t.Fatal("1 MB key is not valid")
	}
}
