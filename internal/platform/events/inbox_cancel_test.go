package events

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/clock"
)

// A wait that ends on its context fails the call and keeps its range: the scan goes back to where the call would have started.
func TestWatchCancelledWaiterKeepsItsRange(t *testing.T) {
	x := guardWorld(t)
	x.deliver(10, 9) // cursor 4, blocker 2
	st := x.stream("")
	d := &Dispatcher{}
	d.watch.st = x.w.st
	st.sem <- struct{}{} // another call owns the stream
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := d.CatchUp(ctx, CatchUpSignal{Queue: "q", Workspace: x.ws, From: pos(1), To: pos(10)}); err == nil {
		t.Fatal("a cancelled wait must fail")
	}
	if !st.dirty || st.dirtyMin != pos(1) || st.users != 0 {
		t.Fatalf("the range is lost: dirty %v at %v, users %d", st.dirty, st.dirtyMin, st.users)
	}
	<-st.sem
	if start, _ := x.w.begin(st, pos(1)); start != pos(1) {
		t.Fatalf("the next call must read from %v, not the cursor", start)
	}
}

// What production does with a failed CatchUp: the delivery was handled before OnCatchUp, the error undoes nothing and nothing retries it, but the gap stays
// open and the next delivery of the stream after the back-off signals the same range again.
func TestWatchFailedCatchUpIsSignalledAgainByTheNextDelivery(t *testing.T) {
	ws, fc := uuid.New(), clock.Fake(t0)
	var sigs []CatchUpSignal
	var errs []error
	d := &Dispatcher{cfg: DispatcherConfig{Clock: fc}}
	d.cfg.OnCatchUp = func(ctx context.Context, s CatchUpSignal) {
		sigs = append(sigs, s)
		d.watch.st[watchKey{"q", "", ws}].sem <- struct{}{} // the stream is busy and the wait ends at once
		c, cancel := context.WithCancel(ctx)
		cancel()
		_, err := d.CatchUp(c, s)
		errs = append(errs, err)
		<-d.watch.st[watchKey{"q", "", ws}].sem
	}
	ctx := context.Background()
	d.hint(ctx, "q", ws, &PosHint{Position: pos(1)})
	d.hint(ctx, "q", ws, &PosHint{Position: pos(5)}) // a gap
	if len(sigs) != 1 || errs[0] == nil {
		t.Fatalf("signals %d errors %v", len(sigs), errs)
	}
	d.hint(ctx, "q", ws, &PosHint{Position: pos(5)}) // a duplicate right away: back-off
	fc.Advance(3 * time.Second)
	d.hint(ctx, "q", ws, &PosHint{Position: pos(6)}) // the next delivery after the back-off
	if len(sigs) != 2 || sigs[1].From != pos(1) || sigs[1].To != pos(6) {
		t.Fatalf("the gap must be signalled again: %+v", sigs)
	}
}

// A signal whose stream was forgotten before its call began still gets one stream and one guard: two calls cannot read at once.
func TestWatchEvictionBeforeTheJoinStillGuards(t *testing.T) {
	x := guardWorld(t)
	x.deliver(10, 9)
	x.w.mu.Lock()
	x.w.evictOne() // between the signal and the call
	x.w.mu.Unlock()
	a := x.w.join("q", x.ws, "", pos(1), pos(10))
	b := x.w.join("q", x.ws, "", pos(1), pos(10))
	if a != b || a.users != 2 {
		t.Fatal("two calls of one stream got different streams")
	}
	if err := x.w.enter(context.Background(), a); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	if err := x.w.enter(ctx, b); err == nil {
		t.Fatal("the second call read at the same time")
	}
}
