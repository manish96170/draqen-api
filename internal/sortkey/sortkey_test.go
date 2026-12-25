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

func TestNonPanickingWrappers(t *testing.T) {
	if Between("b", "a") != "" || BetweenN("b", "a", 2) != nil || BetweenN("", "", -1) != nil {
		t.Fatal("wrappers must return the zero value on error")
	}
	if len(BetweenN("", "", 0)) != 0 {
		t.Fatal("n == 0 gives no keys")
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
