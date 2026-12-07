package events

import (
	"context"
	"testing"
	"time"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

// The stream was forgotten, a newer signal recreated it and began a scan, then an older signal (a lower start) joined and gave up: its range, below the
// recreated tip, is kept, survives the scan that ends meanwhile, and the next call reads it.
func TestWatchAbandonedRangeSurvivesEvictionAndAScan(t *testing.T) {
	x := newWorld(t)
	for n := 1; n <= 10; n++ {
		x.add(n, "", true)
	}
	x.deliver(1, 0)
	x.w.mu.Lock()
	x.w.evictOne()
	x.w.mu.Unlock()
	st := x.w.join("q", x.ws, "", pos(5), pos(10)) // the newer signal recreates the stream
	if err := x.w.enter(context.Background(), st); err != nil {
		t.Fatal(err)
	}
	_, p := x.w.begin(st, pos(5))
	older := x.w.join("q", x.ws, "", pos(1), pos(10))
	x.w.abandon(older, pos(1)) // not scanning: the old rule dropped the range here
	x.w.verify(st, p, []catchRow{{pos(6), true}, {pos(10), true}}, pos(10), true, false)
	x.w.leave(st)
	if !st.dirty || st.dirtyMin != pos(1) {
		t.Fatalf("the abandoned range was dropped: dirty %v at %v", st.dirty, st.dirtyMin)
	}
	x.catchUp(CatchUpSignal{Queue: "q", Workspace: x.ws, From: st.tip, To: pos(10)})
	if !x.done[pos(3)] || st.dirty {
		t.Fatalf("the next call must read the abandoned range: 3 handled %v, dirty %v", x.done[pos(3)], st.dirty)
	}
}

// A cancelled waiter, a row that became visible behind the cursor and a delivery that removes the last blocker: the verification that follows must not move
// the tip over the range nobody has read, nor close the stream and forget the mark.
func TestWatchVerifyKeepsTheTipBelowAnUnreadDirtyRange(t *testing.T) {
	x := guardWorld(t)
	x.deliver(10, 9) // cursor 4, blocker 2, tip 1
	st := x.stream("")
	_, p := x.w.begin(st, pos(1))
	x.w.abandon(x.w.join("q", x.ws, "", pos(1), pos(10)), pos(1))
	x.rows[2].marked = true
	x.w.observe(x.now, "q", x.ws, PosHint{Position: pos(2)}) // the last blocker arrives behind the cursor
	x.w.verify(st, p, []catchRow{{pos(5), true}, {pos(10), true}}, pos(10), true, false)
	if st.tip != pos(1) || !st.dirty || st.dirtyMin != pos(1) {
		t.Fatalf("tip %v dirty %v at %v: the unread range was passed or forgotten", st.tip, st.dirty, st.dirtyMin)
	}
	for i := 0; i < 6 && st.tip != pos(10); i++ { // the budget is 3 rows per call
		x.tick(time.Minute)
		x.catchUp(CatchUpSignal{Queue: "q", Workspace: x.ws, From: st.tip, To: pos(10)})
	}
	if st.tip != pos(10) || st.dirty || !x.done[pos(2)] {
		t.Fatalf("after the rescan: tip %v dirty %v", st.tip, st.dirty)
	}
}

// A pass that began above the mark does not clear it.
func TestWatchPassAboveTheMarkDoesNotClearIt(t *testing.T) {
	x := guardWorld(t)
	x.deliver(10, 9)
	st := x.stream("")
	x.w.abandon(x.w.join("q", x.ws, "", pos(1), pos(10)), pos(1))
	st.dirtyMin, st.dirtyGen = pos(1), st.dirtyGen+1
	p := &pass{epoch: st.epoch, gen: st.dirtyGen, start: pos(4)} // began at 4, above the mark at 1
	x.w.verify(st, p, nil, pos(6), false, false)
	if !st.dirty {
		t.Fatal("a pass that did not read from the mark cleared it")
	}
}

type stuckDB struct{ db.DB }

func (stuckDB) WithTx(ctx context.Context, _ db.TxOptions, _ func(context.Context, db.Tx) error) error {
	<-ctx.Done()
	return ctx.Err()
}

// The wait for the stream and one read are bounded: a call that waits too long gives up and keeps its range, a stuck read fails the call and frees the stream.
func TestWatchWaitAndReadAreBounded(t *testing.T) {
	defer func(w, r time.Duration) { catchWait, catchRead = w, r }(catchWait, catchRead)
	catchWait, catchRead = 20*time.Millisecond, 20*time.Millisecond
	x := guardWorld(t)
	x.deliver(10, 9)
	st := x.stream("")
	d := &Dispatcher{cfg: DispatcherConfig{DB: stuckDB{}}}
	d.watch.st = x.w.st
	sig := CatchUpSignal{Queue: "q", Workspace: x.ws, From: pos(1), To: pos(10)}
	st.sem <- struct{}{} // a stuck reader owns the stream
	if _, err := d.CatchUp(context.Background(), sig); err == nil || !st.dirty || st.dirtyMin != pos(1) || st.users != 0 {
		t.Fatalf("wait limit: err %v dirty %v users %d", err, st.dirty, st.users)
	}
	<-st.sem
	if _, err := d.CatchUp(context.Background(), sig); err == nil || len(st.sem) != 0 || st.users != 0 {
		t.Fatalf("read limit: err %v guard %d users %d", err, len(st.sem), st.users)
	}
}

// A closed stream (nothing handled above the tip) that a call gave up on is not forgotten by a pass that began before: the mark stays and the stream stays open.
func TestWatchClosedStreamKeepsAMarkSetDuringAPass(t *testing.T) {
	x := newWorld(t)
	for n := 1; n <= 10; n++ {
		x.add(n, "", true)
	}
	x.deliver(1, 0)
	x.deliver(10, 9)
	for i := 0; i < 5 && x.tip("") != 10; i++ {
		x.tick(time.Minute)
		x.deliver(10, 9)
	}
	st := x.stream("")
	if st.tip != pos(10) || len(st.handled) != 0 {
		t.Fatalf("setup: tip %v handled %d", st.tip, len(st.handled))
	}
	_, p := x.w.begin(st, pos(10))
	x.w.abandon(x.w.join("q", x.ws, "", pos(8), pos(10)), pos(8))
	x.w.verify(st, p, nil, pos(10), true, false)
	if !st.dirty || st.dirtyMin != pos(8) {
		t.Fatalf("the mark was forgotten: dirty %v at %v", st.dirty, st.dirtyMin)
	}
	x.tick(time.Minute)
	x.add(11, "", true)
	h := PosHint{Position: pos(11), Prev: &PrevHint{Position: pos(10)}}
	if sig, ok, _ := x.w.observe(x.now, "q", x.ws, h); !ok || sig.From != pos(10) || st.tip != pos(10) {
		t.Fatalf("a stream with a mark waiting must signal and not chain over it: %+v %v tip %v", sig, ok, st.tip)
	}
}
