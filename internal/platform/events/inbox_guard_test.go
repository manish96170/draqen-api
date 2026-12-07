package events

import (
	"context"
	"errors"
	"testing"
	"time"
)

func guardWorld(t *testing.T) *world {
	x := newWorld(t)
	x.budget = 3
	x.add(1, "", true)
	x.add(2, "", false) // blocker
	for n := 3; n <= 10; n++ {
		x.add(n, "", true)
	}
	x.deliver(1, 0)
	return x
}

// Calls of one stream are serialized: while the first one reads the second waits, then reads its own range; neither moves the tip over the blocker.
func TestWatchCallsOfOneStreamAreSerialized(t *testing.T) {
	x := guardWorld(t)
	held := 0
	x.hold = func() bool { held++; return held == 1 }
	x.deliver(10, 9) // call A: reads 2, 3, 4, stays open
	x.tick(time.Minute)
	x.deliver(10, 9) // call B waits for the guard
	if len(x.waiters) != 1 || len(x.pending) != 1 {
		t.Fatalf("setup: %d waiters, %d open calls", len(x.waiters), len(x.pending))
	}
	x.flush()
	if len(x.waiters) != 0 || x.tip("") != 1 || !x.done[pos(10)] {
		t.Fatalf("waiters %d tip %d 10 handled %v", len(x.waiters), x.tip(""), x.done[pos(10)])
	}
}

// A delivery behind the cursor, while a call is reading, does not give the stream to a second reader, and the call's result is still applied: the cursor goes
// back to the delivery, not to the tip.
func TestWatchDeliveryBehindTheCursorKeepsTheGuard(t *testing.T) {
	x := guardWorld(t)
	st := x.w.join("q", x.ws, "", pos(1), pos(10))
	if err := x.w.enter(context.Background(), st); err != nil {
		t.Fatal(err)
	}
	start, p := x.w.begin(st, pos(1))
	x.w.observe(x.now, "q", x.ws, PosHint{Position: pos(5)}) // maxSeen 5, handled 5
	st.cursor, st.scanning = pos(5), true
	x.w.observe(x.now, "q", x.ws, PosHint{Position: pos(3)}) // behind the cursor
	other := x.w.join("q", x.ws, "", pos(1), pos(10))
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	if err := x.w.enter(ctx, other); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("a second reader got the stream: %v", err)
	}
	x.w.drop(other)
	x.w.verify(st, p, []catchRow{{pos(2), false}, {pos(5), true}, {pos(6), true}}, pos(6), false, false)
	x.w.leave(st)
	if st.cursor != pos(3) || !st.scanning || st.users != 0 || start != pos(1) {
		t.Fatalf("cursor %v scanning %v users %d", st.cursor, st.scanning, st.users)
	}
}

// The next call resumes at the lowest delivery behind the cursor, not at the tip and not past it.
func TestWatchResumesAtTheLowestDeliveryBehindTheCursor(t *testing.T) {
	x := newWorld(t)
	x.budget = 5
	x.add(1, "", true)
	x.add(2, "", false)
	x.add(3, "", true)
	x.add(4, "", false)
	for n := 5; n <= 30; n++ {
		x.add(n, "", true)
	}
	x.deliver(1, 0)
	x.deliver(30, 29) // reads 2..6: cursor 6, blockers 2 and 4
	if st := x.stream(""); st.cursor != pos(6) {
		t.Fatalf("setup: cursor %v", st.cursor)
	}
	x.mark(4)
	x.deliver(4, 0) // behind the cursor: the late delivery signals at once, the call resumes at 4
	if st := x.stream(""); st.cursor != pos(9) || x.scanned != 10 {
		t.Fatalf("cursor %v scanned %d: the call must read 5..9", st.cursor, x.scanned)
	}
}

// Partial scans that make no progress do not reset the back-off, and a failed one never does.
func TestWatchBackoffResetsOnlyOnProgress(t *testing.T) {
	x := guardWorld(t)
	x.deliver(10, 9) // reads 2, 3, 4: progress
	st := x.stream("")
	if !st.next.IsZero() {
		t.Fatalf("progress must reset the back-off: %v", st.next)
	}
	st.next = x.now.Add(time.Minute)
	run := func(failed bool) {
		start, p := x.w.begin(st, pos(1))
		x.w.verify(st, p, nil, start, false, failed)
	}
	run(false) // nothing new
	run(true)
	if st.next.IsZero() {
		t.Fatal("a scan without progress or a failed one reset the back-off")
	}
}

// A stream that a call uses is not forgotten.
func TestWatchStreamInUseIsNotEvicted(t *testing.T) {
	x := guardWorld(t)
	st := x.w.join("q", x.ws, "", pos(1), pos(10))
	x.w.mu.Lock()
	x.w.evictOne()
	_, there := x.w.st[watchKey{"q", "", x.ws}]
	x.w.mu.Unlock()
	if !there {
		t.Fatal("a stream with a user was evicted")
	}
	x.w.drop(st)
	x.w.mu.Lock()
	x.w.evictOne()
	_, there = x.w.st[watchKey{"q", "", x.ws}]
	x.w.mu.Unlock()
	if there {
		t.Fatal("an idle stream must be evictable")
	}
}
