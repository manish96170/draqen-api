package queue

import (
	"errors"
	"fmt"
	"testing"
	"time"
)

func TestPermanentWrapsAndNilStaysNil(t *testing.T) {
	base := errors.New("bad input")
	if Permanent(nil) != nil || IsPermanent(nil) || IsPermanent(base) {
		t.Fatal("nil or a plain error was treated as permanent")
	}
	p := Permanent(base)
	if !IsPermanent(p) || !errors.Is(p, base) || p.Error() != base.Error() {
		t.Fatalf("Permanent lost the cause: %v", p)
	}
	if !IsPermanent(fmt.Errorf("wrapped: %w", p)) {
		t.Fatal("a wrapped Permanent must stay permanent")
	}
}

func TestBackoffDoublesAndCapsAtOneHour(t *testing.T) {
	cases := []struct {
		attempt int
		want    time.Duration
	}{{0, 0}, {1, 30 * time.Second}, {2, time.Minute}, {3, 2 * time.Minute}, {7, 32 * time.Minute}, {8, time.Hour}, {50, time.Hour}, {1 << 30, time.Hour}}
	for _, c := range cases {
		if got := Backoff(30*time.Second, c.attempt); got != c.want {
			t.Errorf("attempt %d: %v, want %v", c.attempt, got, c.want)
		}
	}
	if Backoff(0, 3) != 0 || Backoff(-time.Second, 3) != 0 {
		t.Fatal("a non-positive base has no backoff")
	}
}

func TestDeferCarriesTheTimeAndPermanentWins(t *testing.T) {
	at := time.Unix(1000, 0)
	if _, ok := DeferredUntil(nil); ok {
		t.Fatal("nil is not a defer")
	}
	if _, ok := DeferredUntil(errors.New("x")); ok {
		t.Fatal("a plain error is not a defer")
	}
	got, ok := DeferredUntil(fmt.Errorf("wrapped: %w", Defer(at)))
	if !ok || !got.Equal(at) {
		t.Fatalf("got %v %v", got, ok)
	}
	if IsPermanent(Defer(at)) {
		t.Fatal("a defer is not permanent")
	}
}
