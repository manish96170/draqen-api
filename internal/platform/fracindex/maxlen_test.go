package fracindex

import (
	"errors"
	"testing"
)

func TestTryBetweenNeverExceedsMaxLen(t *testing.T) {
	hi := "W"
	for i := 0; i < 1000; i++ {
		k, err := TryBetween("V", hi)
		if err != nil {
			if !errors.Is(err, ErrTooLong) {
				t.Fatalf("insert %d: %v", i, err)
			}
			return
		}
		if len(k) > MaxLen {
			t.Fatalf("insert %d: key length %d > %d", i, len(k), MaxLen)
		}
		hi = k
	}
	t.Fatal("expected ErrTooLong before 1000 same-neighbour inserts")
}

func TestTryBetweenRejectsOverlongBound(t *testing.T) {
	long := make([]byte, MaxLen+1)
	for i := range long {
		long[i] = 'V'
	}
	if _, err := TryBetween("", string(long)); !errors.Is(err, ErrAlphabet) {
		t.Fatalf("err = %v", err)
	}
}

func TestTryBetweenNOverflow(t *testing.T) {
	lo, hi := "V", "W"
	for {
		k, err := TryBetween(lo, hi)
		if err != nil {
			break
		}
		hi = k
	}
	if _, err := TryBetweenN(lo, hi, 5); !errors.Is(err, ErrTooLong) {
		t.Fatalf("err = %v", err)
	}
}
