package events

import (
	"context"
	"testing"
	"time"
)

// A call that fails (here a panic: no database) or whose wait ends on its context gives the guard back and ends its use.
func TestWatchPanicAndCancelReleaseTheStream(t *testing.T) {
	x := guardWorld(t)
	d := &Dispatcher{}
	d.watch.st = x.w.st
	func() {
		defer func() { _ = recover() }()
		_, _ = d.CatchUp(context.Background(), CatchUpSignal{Queue: "q", Workspace: x.ws, From: pos(1), To: pos(10)})
	}()
	st := x.stream("")
	if len(st.sem) != 0 || st.users != 0 {
		t.Fatalf("after a panic: guard %d users %d", len(st.sem), st.users)
	}
	st.sem <- struct{}{} // another call owns it
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := d.CatchUp(ctx, CatchUpSignal{Queue: "q", Workspace: x.ws, From: pos(1), To: pos(10)}); err == nil {
		t.Fatal("a cancelled wait must fail")
	}
	if st.users != 0 || len(st.sem) != 1 {
		t.Fatalf("after a cancelled wait: guard %d users %d", len(st.sem), st.users)
	}
}

// A call that began before the stream was reset (the gap expired, the oldest gap was given up) is stale: it changes nothing.
func TestWatchResetMakesAnOlderCallStale(t *testing.T) {
	x := guardWorld(t)
	x.deliver(10, 9)
	st := x.stream("")
	_, p := x.w.begin(st, pos(1))
	x.tick(2 * gapMaxAge)
	x.w.observe(x.now, "q", x.ws, PosHint{Position: pos(10)}) // the gap is given up: reset
	x.w.verify(st, p, []catchRow{{pos(11), true}}, pos(12), false, false)
	if st.tip != pos(10) {
		t.Fatalf("a stale call wrote its state back: tip %v", st.tip)
	}
}

// Only a call that began after the delivery and did not fail has seen what the delivery pointed at.
func TestWatchFailedCallKeepsTheDirtyMark(t *testing.T) {
	x := guardWorld(t)
	x.deliver(10, 9) // cursor 4, blocker 2
	st := x.stream("")
	x.rows[2].marked = true
	x.w.observe(x.now, "q", x.ws, PosHint{Position: pos(2)}) // behind the cursor
	start, p := x.w.begin(st, pos(1))
	if start != pos(2) {
		t.Fatalf("the call must resume at the delivery, not at %v", start)
	}
	x.w.verify(st, p, nil, pos(6), false, true) // fails
	if !st.dirty {
		t.Fatal("a failed call cleared the dirty mark")
	}
	_, p = x.w.begin(st, pos(1))
	x.w.verify(st, p, []catchRow{{pos(5), true}}, pos(6), false, false)
	if st.dirty || st.cursor != pos(6) {
		t.Fatalf("dirty %v cursor %v", st.dirty, st.cursor)
	}
}

// Deliveries behind the cursor, one after the other, during partial scans: the scan keeps going forward and the rows behind the blockers are reached.
func TestWatchDeliveriesBehindTheCursorDoNotLivelock(t *testing.T) {
	x := newWorld(t)
	x.budget = 5
	x.add(1, "", true)
	for n := 2; n <= 60; n++ {
		x.add(n, "", false)
	}
	for n := 61; n <= 70; n++ {
		x.add(n, "", true)
	}
	x.deliver(1, 0)
	x.deliver(70, 69)
	for n := 2; n <= 60; n++ { // each blocker arrives by the transport, behind the cursor, and is marked
		x.mark(n)
		x.tick(time.Second)
		x.deliver(n, 0)
	}
	for i := 0; i < 20 && x.tip("") != 70; i++ {
		x.tick(time.Minute)
		x.deliver(70, 69)
	}
	if x.tip("") != 70 || !x.done[pos(65)] || x.lost != 0 {
		t.Fatalf("tip %d lost %d scanned %d", x.tip(""), x.lost, x.scanned)
	}
}
