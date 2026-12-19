package scheduler

import (
	"errors"
	"testing"
	"time"
)

// Dotted names (system.daily, usage.rollover) are job kinds run by a tick, never schedulable ticks.
func TestNewRejectsDottedAndMalformedTickNames(t *testing.T) {
	for _, n := range []string{"system.daily", "usage.rollover", "issues.reconcile_rollups", "a_b", ".x", "1a", "a b", "A.b", "a/b"} {
		if _, err := New(fakeDB{}, Tick{Name: n, Cadence: time.Minute, Run: noop}); !errors.Is(err, ErrBadTick) {
			t.Fatalf("%q accepted", n)
		}
	}
	for _, n := range []string{"tick-sla", "tick-daily-0330"} {
		if s, err := New(fakeDB{}, Tick{Name: n, Cadence: time.Minute, Run: noop}); err != nil || !s.Has(n) {
			t.Fatalf("%s: %v", n, err)
		}
	}
}
