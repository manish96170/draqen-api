package events

import (
	"context"
	"testing"
	"time"
)

// pendingWorld: rows 1..10, row 2 not yet relayed, a budget of 3 rows per call so a pass spans calls.
func pendingWorld(t *testing.T) *world {
	x := newWorld(t)
	x.budget = 3
	x.add(1, "", true)
	x.add(2, "", false)
	for n := 3; n <= 10; n++ {
		x.add(n, "", true)
	}
	x.deliver(1, 0)
	return x
}

// A row behind the cursor becomes relayed while a later signal is refused: the follow-up rescans from the tip and finds it.
func TestWatchFollowUpRescansBehindTheCursor(t *testing.T) {
	x := pendingWorld(t)
	held := 0
	x.hold = func() bool { held++; return held == 1 }
	x.deliver(10, 9) // call A reads 2, 3, 4 (cursor 4) and stays open
	x.rows[2].marked = true
	x.tick(time.Minute)
	x.deliver(10, 9) // refused
	x.flush()
	if !x.done[pos(2)] || x.tip("") != 10 {
		t.Fatalf("row 2 behind the cursor was skipped: handled %v, tip %d", x.done[pos(2)], x.tip(""))
	}
}

// The follow-up fails: the wider range stays pending, so the retry of the original narrower signal still reads it.
func TestWatchFailedFollowUpKeepsTheWiderRange(t *testing.T) {
	x := newWorld(t)
	for n := 1; n <= 5; n++ {
		x.add(n, "", true)
	}
	x.deliver(1, 0)
	held := 0
	x.hold = func() bool { held++; return held == 1 }
	x.deliver(3, 0) // (1,3] held
	x.tick(10 * time.Second)
	x.deliver(5, 0) // (1,5] refused
	x.fail = true
	x.flush() // the follow-up fails
	x.fail = false
	if x.done[pos(4)] {
		t.Fatal("setup: the follow-up must have failed")
	}
	x.catchUp(CatchUpSignal{Queue: "q", Workspace: x.ws, From: pos(1), To: pos(3)}) // the retry of the narrow signal
	if !x.done[pos(4)] || x.tip("") != 5 {
		t.Fatalf("the wider range was lost: 4 handled %v, tip %d", x.done[pos(4)], x.tip(""))
	}
}

// A failed or stale call must not consume the pending range.
func TestWatchFailedAndStaleCallsKeepThePendingRange(t *testing.T) {
	x := pendingWorld(t)
	x.deliver(10, 9)
	_, _, a, _ := x.w.begin("q", x.ws, "", pos(1), pos(10))
	x.w.begin("q", x.ws, "", pos(1), pos(10)) // refused: pending
	x.tick(time.Minute)
	x.w.observe(x.now, "q", x.ws, PosHint{Position: pos(2)}) // restart: a is stale
	x.w.verify("q", x.ws, "", a, nil, pos(1), false, true)
	if !x.stream("").pending {
		t.Fatal("a stale failed call consumed the pending range")
	}
	_, _, b, _ := x.w.begin("q", x.ws, "", pos(1), pos(10))
	_, more := x.w.verify("q", x.ws, "", b, nil, pos(1), true, true) // fails
	if !x.stream("").pending || more {
		t.Fatalf("a failed call consumed the pending range (pending %v more %v)", x.stream("").pending, more)
	}
}

// A panic in the read (nil database here) unwinds through CatchUp: the stream is released and the pending range kept.
func TestWatchPanicKeepsThePendingRange(t *testing.T) {
	x := pendingWorld(t)
	x.deliver(10, 9)
	_, _, a, _ := x.w.begin("q", x.ws, "", pos(1), pos(10))
	x.w.begin("q", x.ws, "", pos(1), pos(10)) // refused: pending
	x.w.verify("q", x.ws, "", a, nil, pos(1), false, true)
	x.stream("").next = x.now.Add(time.Minute)
	d := &Dispatcher{}
	d.watch.st = x.w.st
	func() {
		defer func() { _ = recover() }()
		_, _ = d.CatchUp(context.Background(), CatchUpSignal{Queue: "q", Workspace: x.ws, From: pos(1), To: pos(10)})
	}()
	s := d.watch.st[watchKey{"q", "", x.ws}]
	if s.active != nil || !s.pending || s.next.IsZero() { // and the back-off deadline is not reset
		t.Fatalf("after a panic: active %v pending %v next %v", s.active != nil, s.pending, s.next)
	}
}

// A refusal that arrives while a call that began on a pending range is under way keeps the range pending: that call read before it.
func TestWatchRefusalDuringTheFollowUpStaysPending(t *testing.T) {
	x := pendingWorld(t)
	x.deliver(10, 9)
	_, _, a, _ := x.w.begin("q", x.ws, "", pos(1), pos(10))
	x.w.begin("q", x.ws, "", pos(1), pos(10)) // refused: pending
	_, more := x.w.verify("q", x.ws, "", a, nil, pos(1), true, false)
	if !more {
		t.Fatal("the pending range needs a call")
	}
	_, _, b, _ := x.w.begin("q", x.ws, "", pos(1), pos(10))
	x.w.begin("q", x.ws, "", pos(1), pos(10)) // refused again while b reads
	_, more = x.w.verify("q", x.ws, "", b, nil, pos(1), true, false)
	if !more || !x.stream("").pending {
		t.Fatalf("a refusal during the follow-up was consumed (pending %v more %v)", x.stream("").pending, more)
	}
}
