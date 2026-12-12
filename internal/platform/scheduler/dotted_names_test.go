package scheduler

import (
	"errors"
	"testing"
	"time"
)

// The F27 6.4 schedule table lists dotted names (system.daily, usage.rollover) next to tick-* names, so the real scheduler must accept them.
func TestNewAcceptsDottedTickNames(t *testing.T) {
	for _, n := range []string{"system.daily", "usage.rollover", "issues.reconcile_rollups", "system.idempotency_purge", "tick-sla"} {
		s, err := New(fakeDB{}, Tick{Name: n, Cadence: time.Minute, Run: noop})
		if err != nil || !s.Has(n) {
			t.Fatalf("%s: %v", n, err)
		}
	}
	for _, n := range []string{".x", "1a", "a b", "A.b", "a/b"} {
		if _, err := New(fakeDB{}, Tick{Name: n, Cadence: time.Minute, Run: noop}); !errors.Is(err, ErrBadTick) {
			t.Fatalf("%q accepted", n)
		}
	}
}
