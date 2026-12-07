package events

import (
	"testing"
	"time"
)

// A call refused because a pass is under way must not lose its range: the pass covers (1,3], position 5 is delivered after the retry deadline, the signal
// for (1,5] is refused, and when the pass ends the relayed row 4 is still handled without another delivery.
func TestWatchRefusedRangeIsCoveredWhenThePassEnds(t *testing.T) {
	x := newWorld(t)
	for n := 1; n <= 5; n++ {
		x.add(n, "", true)
	}
	x.deliver(1, 0)
	held := 0
	x.hold = func() bool { held++; return held == 1 } // only the first call stays open
	x.deliver(3, 0)                                   // gap (1,3]: held
	x.tick(10 * time.Second)
	x.deliver(5, 0) // signal (1,5]: refused
	if len(x.sigs) != 2 || x.done[pos(4)] || len(x.pending) != 1 {
		t.Fatalf("setup: signals %d, 4 handled %v, held %d", len(x.sigs), x.done[pos(4)], len(x.pending))
	}
	x.flush()
	if !x.done[pos(4)] || x.tip("") != 5 {
		t.Fatalf("the refused range was lost: 4 handled %v, tip %d", x.done[pos(4)], x.tip(""))
	}
}

// A refused range is not lost either when the pass in flight was restarted meanwhile: its stale call hands the range on.
func TestWatchStaleCallHandsOnTheRefusedRange(t *testing.T) {
	x := newWorld(t)
	x.budget = 3
	x.add(1, "", true)
	x.add(2, "", false)
	for n := 3; n <= 10; n++ {
		x.add(n, "", true)
	}
	x.deliver(1, 0)
	x.deliver(10, 9)
	_, a, _ := x.w.begin("q", x.ws, "", pos(1), pos(10))
	if _, _, ok := x.w.begin("q", x.ws, "", pos(1), pos(10)); ok {
		t.Fatal("a second call must be refused")
	}
	x.tick(time.Minute)
	x.w.observe(x.now, "q", x.ws, PosHint{Position: pos(2)}) // below the cursor: the pass restarts
	_, f := x.w.verify("q", x.ws, "", a, nil, pos(10), true, false)
	if !f.ok || f.to != pos(10) || f.from != pos(1) {
		t.Fatalf("follow-up %+v", f)
	}
}
