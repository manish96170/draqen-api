package events

import (
	"testing"
	"time"
)

// Sparse queue: thousands of rows of other queues lie between the tip and an event of this queue. The catch-up filters them out (they are not stream rows),
// so lost event 5002 is reached in a single call whatever the page budget.
func TestWatchSparseQueueBehindManyOtherRows(t *testing.T) {
	x := newWorld(t)
	x.budget = 3
	x.add(1, "", true)
	for n := 2; n <= 5001; n++ {
		x.addOther(n)
	}
	x.add(5002, "", true) // relayed, lost by the transport
	x.add(5003, "", true)
	x.deliver(1, 0)
	x.deliver(5003, 5002)
	if !x.done[pos(5002)] || x.tip("") != 5003 || x.scanned > 3 {
		t.Fatalf("5002 handled %v tip %d scanned %d", x.done[pos(5002)], x.tip(""), x.scanned)
	}
}

// The scan cursor is independent of the tip: an unfinished pass resumes where it stopped, a finished one starts again at the tip, and a delivery that
// lands below the cursor restarts the pass.
func TestWatchCursorPersistsAcrossCallsAndResets(t *testing.T) {
	x := newWorld(t)
	x.budget = 2
	x.add(1, "", true)
	x.add(2, "", false) // blocker
	for n := 3; n <= 8; n++ {
		x.add(n, "", true)
	}
	x.deliver(1, 0)
	x.deliver(8, 7) // a catch-up reads 2, 3 and stops: budget 2
	s := x.stream("")
	if !s.scanning || s.cursor != pos(3) || s.tip.SyncID != 1 {
		t.Fatalf("cursor %v scanning %v tip %v", s.cursor, s.scanning, s.tip)
	}
	for i := 0; i < 3; i++ { // each retry resumes at the cursor, not at the tip
		x.tick(time.Minute)
		x.deliver(8, 7)
	}
	if s.cursor != pos(8) && s.scanning {
		t.Fatalf("cursor %v", s.cursor)
	}
	if x.scanned > 10 || !x.done[pos(7)] || x.tip("") != 1 {
		t.Fatalf("each row must be read about once per pass: scanned %d, tip %d", x.scanned, x.tip(""))
	}
	x.tick(time.Minute)
	x.deliver(8, 7) // pass complete earlier: starts again at the tip and finds 2 still unmarked
	x.mark(2)       // marked while a pass is under way: the next pass sees it
	for i := 0; i < 8 && x.tip("") != 8; i++ {
		x.tick(time.Minute)
		x.deliver(8, 7)
	}
	if x.tip("") != 8 || !x.done[pos(2)] {
		t.Fatalf("a new pass must see the row marked meanwhile: tip %d", x.tip(""))
	}
	// a delivery below the cursor restarts the pass
	y := newWorld(t)
	y.budget = 1
	y.add(1, "", true)
	y.add(2, "", false)
	y.add(3, "", true)
	y.add(4, "", true)
	y.deliver(1, 0)
	y.deliver(4, 3)
	if st := y.stream(""); !st.scanning || st.cursor.SyncID < 2 {
		t.Fatalf("cursor %v", st.cursor)
	}
	y.mark(2)
	y.deliver(2, 0)
	if st := y.stream(""); st.scanning && st.cursor.SyncID > 1 && len(st.blocked) > 0 {
		t.Fatalf("the late delivery must restart the pass: %+v", st)
	}
}
