package events

import (
	"testing"
	"time"
)

// Two catch-ups of one stream must not share a cursor and a blocker set: with tip 1, blocker 2 and cursor 4 the second one would complete over what the
// first never saw and move the tip past the unhandled row 2.
func TestWatchOverlappingPassesDoNotSkipABlocker(t *testing.T) {
	x := newWorld(t)
	x.budget = 3
	x.add(1, "", true)
	x.add(2, "", false) // blocker
	for n := 3; n <= 10; n++ {
		x.add(n, "", true)
	}
	x.deliver(1, 0)
	x.deliver(10, 9) // reads 2, 3, 4: the pass is unfinished, cursor 4
	if s := x.stream(""); !s.scanning || s.cursor != pos(4) || s.tip != pos(1) {
		t.Fatalf("setup: cursor %v scanning %v tip %v", s.cursor, s.scanning, s.tip)
	}
	sig := CatchUpSignal{Queue: "q", Workspace: x.ws, From: pos(1), To: pos(10)}
	fromA, _, a, okA := x.w.begin("q", x.ws, "", sig.From, sig.To)
	_, _, b, okB := x.w.begin("q", x.ws, "", sig.From, sig.To)
	if !okA || fromA != pos(4) || okB {
		t.Fatalf("a second call must be refused while the first is under way: A %v from %v, B %v", okA, fromA, okB)
	}
	rows := []catchRow{{pos(5), true}, {pos(6), true}, {pos(7), true}, {pos(8), true}, {pos(9), true}, {pos(10), true}}
	_, _ = x.w.verify("q", x.ws, "", a, rows, pos(10), true, false)
	_, _ = x.w.verify("q", x.ws, "", b, rows, pos(10), true, false) // a refused call has no token: it changes nothing
	if x.tip("") != 1 {
		t.Fatalf("tip %d moved over the unhandled row 2", x.tip(""))
	}
}

// A call whose pass was restarted meanwhile (a delivery below the cursor) is stale: it must not write its cursor and blockers back.
func TestWatchRestartedPassDiscardsTheStaleCall(t *testing.T) {
	x := newWorld(t)
	x.budget = 3
	x.add(1, "", true)
	x.add(2, "", false)
	for n := 3; n <= 10; n++ {
		x.add(n, "", true)
	}
	x.deliver(1, 0)
	x.deliver(10, 9)
	_, _, a, _ := x.w.begin("q", x.ws, "", pos(1), pos(10))
	x.rows[2].marked = true
	x.tick(time.Minute)
	x.w.observe(x.now, "q", x.ws, PosHint{Position: pos(2)}) // below the cursor: the pass restarts
	if s := x.stream(""); s.active != nil || s.scanning {
		t.Fatalf("the pass must restart: %+v", s)
	}
	_, _ = x.w.verify("q", x.ws, "", a, []catchRow{{pos(5), true}}, pos(10), true, false)
	if s := x.stream(""); s.tip != pos(1) || s.cursor != (Position{}) || s.scanning {
		t.Fatalf("the stale call changed the stream: tip %v cursor %v", s.tip, s.cursor)
	}
}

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
