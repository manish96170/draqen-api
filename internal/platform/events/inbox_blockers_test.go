package events

import (
	"testing"
	"time"
)

// More unrelayed rows than the blocker cap, then a relayed one: the cursor keeps moving, the relayed row is handled, and the tip stays below the blockers.
func TestWatchBlockerRunLongerThanTheCap(t *testing.T) {
	const run = 2500 // > handledCap
	x := newWorld(t)
	x.budget = 400
	x.add(1, "", true)
	for n := 2; n <= run+1; n++ {
		x.add(n, "", false)
	}
	last := run + 3
	x.add(last-1, "", true)
	x.add(last, "", true)
	x.deliver(1, 0)
	x.deliver(last, last-1)
	for i := 0; i < 20 && !x.done[pos(last-1)]; i++ {
		x.tick(time.Minute)
		x.deliver(last, last-1)
	}
	if !x.done[pos(last-1)] {
		t.Fatalf("the relayed row behind the blocker run was never reached (scanned %d)", x.scanned)
	}
	if x.tip("") != 1 {
		t.Fatalf("tip %d must stay below the first blocker", x.tip(""))
	}
	for n := 2; n <= run+1; n++ { // the blockers are relayed: a catch-up feeds them and the tip follows
		x.mark(n)
	}
	for i := 0; i < 60 && x.tip("") != int64(last); i++ {
		x.tick(time.Minute)
		x.deliver(last, last-1)
	}
	if x.tip("") != int64(last) || x.lost != 0 {
		t.Fatalf("tip %d lost %d", x.tip(""), x.lost)
	}
}

// A read that fails before any progress keeps the back-off: a duplicate delivery right after must not read again.
func TestWatchFailedReadKeepsTheBackoff(t *testing.T) {
	x := newWorld(t)
	x.add(1, "", true)
	x.add(2, "", true)
	x.add(3, "", true)
	x.deliver(1, 0)
	x.fail = true
	x.deliver(3, 0) // gap: the catch-up fails
	if len(x.sigs) != 1 {
		t.Fatalf("signals %d", len(x.sigs))
	}
	x.tick(time.Millisecond)
	x.deliver(3, 0)
	if len(x.sigs) != 1 {
		t.Fatalf("a duplicate 1 ms after a failed read signalled again (%d signals)", len(x.sigs))
	}
	x.tick(2 * time.Second)
	x.deliver(3, 0)
	if len(x.sigs) != 2 || x.sigs[1].From != pos(1) {
		t.Fatalf("after the back-off the catch-up must run again: %d signals", len(x.sigs))
	}
	x.fail = false
	x.tick(4 * time.Second)
	x.deliver(3, 0)
	if x.tip("") != 3 || !x.done[pos(2)] {
		t.Fatalf("tip %d", x.tip(""))
	}
}
