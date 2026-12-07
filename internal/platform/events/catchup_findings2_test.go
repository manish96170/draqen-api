package events

import (
	"context"
	"errors"
	"reflect"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
)

// Finding 3: an idle stream with pending state was evicted at capacity. There is no in-memory state; 30000 other streams change nothing.
func TestFinding3AnIdleStreamKeepsItsPendingStateWhateverElseHappens(t *testing.T) {
	w := newWorld(t)
	w.add(1, false)
	w.addMany(2, 3, true)
	if _, err := w.catchUp(context.Background()); err != nil {
		t.Fatal(err)
	}
	before := w.state()
	for i := 0; i < 30000; i++ {
		_ = w.start(context.Background(), catchKey{queue: "q", ws: uuid.New()})
	}
	w.d = &Dispatcher{cfg: w.d.cfg, store: w, deliver: w.handle}
	if !reflect.DeepEqual(w.state(), before) {
		t.Fatal("state changed")
	}
	w.mark(1)
	w.clk.Advance(gapBackoff)
	if _, err := w.catchUp(context.Background()); err != nil || w.effect(1) != 1 {
		t.Fatalf("the pending row must still be found: %v", err)
	}
}

// Finding 4: an older range was lost when a page read timed out before the scan recorded anything, and a failed read bypassed the back-off. The durable
// tip does not move, the failure starts the back-off, and the retry reads everything from the tip.
func TestFinding4AFirstPageTimeoutLosesNothingAndKeepsTheBackoff(t *testing.T) {
	w := newWorld(t)
	w.addMany(1, 5, true)
	w.onPage = func(Position, int) error { return context.DeadlineExceeded }
	if _, err := w.catchUp(context.Background()); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal(err)
	}
	if s := w.state(); s.Tip != (Position{}) || s.Token != "" || s.NextAt != t0.Add(gapBackoff).UnixMicro() {
		t.Fatalf("%+v", s)
	}
	w.onPage = nil
	w.froms = nil
	if n, err := w.catchUp(context.Background()); err != nil || n != 0 || len(w.froms) != 0 {
		t.Fatalf("a failed read must not bypass the back-off: %d %v %d reads", n, err, len(w.froms))
	}
	w.clk.Advance(gapBackoff)
	if _, err := w.catchUp(context.Background()); err != nil {
		t.Fatal(err)
	}
	wantState(t, w, pos(5), pos(5))
	for n := 1; n <= 5; n++ {
		if w.effect(n) != 1 {
			t.Fatalf("row %d missed", n)
		}
	}
}

// Finding 5: timed-out waiters repeatedly invalidated a long pass. A caller that finds the lease taken changes nothing but one flag; the holder's pass is
// never restarted, reads each page once, and the flag buys at most one more read from the tip (which finds a row relayed meanwhile).
func TestFinding5WaitersNeverDisturbALongPass(t *testing.T) {
	w := newWorld(t)
	w.add(1, false)
	w.addMany(2, 2500, true)
	inPass, release := make(chan struct{}), make(chan struct{})
	w.onPage = func(_ Position, call int) error {
		if call == 2 {
			close(inPass)
			<-release
		}
		return nil
	}
	done := make(chan error, 1)
	go func() { _, err := w.catchUp(context.Background()); done <- err }()
	<-inPass
	before := w.state()
	var wg sync.WaitGroup
	for i := 0; i < 40; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			ctx, cancel := context.WithTimeout(context.Background(), time.Millisecond)
			defer cancel()
			_, _ = w.catchUp(ctx)
		}()
	}
	wg.Wait()
	after := w.state()
	after.Req = before.Req
	if !reflect.DeepEqual(after, before) {
		t.Fatalf("waiters changed the state:\n%+v\n%+v", before, after)
	}
	w.onPage = nil
	w.mark(1) // relayed while the holder reads: the flag the waiters left buys one more read, which finds it
	close(release)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	w.mu.Lock()
	reads, feeds := len(w.froms), w.feeds
	w.mu.Unlock()
	wantState(t, w, pos(2500), pos(2500))
	if feeds > 2*2500 || reads > 3*(1+maxReruns) || w.effect(1) != 1 {
		t.Fatalf("%d feeds, %d page reads: the pass must not restart", feeds, reads)
	}
}

// Finding 6: a stuck handler or database held the guard indefinitely. The lease runs out by itself: while it is live nobody else reads, afterwards a second
// caller finishes the work and the stuck one, when it wakes, is refused and changes nothing.
func TestFinding6AStuckHandlerLosesTheLeaseAndCannotWriteWhenItWakes(t *testing.T) {
	w := newWorld(t)
	w.addMany(1, 5, true)
	stuck, wake := make(chan struct{}), make(chan struct{})
	var once sync.Once
	w.onFeed = func(uuid.UUID) error {
		first := false
		once.Do(func() { first = true })
		if first {
			close(stuck)
			<-wake
		}
		return nil
	}
	done := make(chan error, 1)
	go func() { _, err := w.catchUp(context.Background()); done <- err }()
	<-stuck
	if n, err := w.catchUp(context.Background()); err != nil || n != 0 {
		t.Fatalf("a live lease keeps others out: %d %v", n, err)
	}
	w.clk.Advance(leaseFor + time.Second)
	if n, err := w.catchUp(context.Background()); err != nil || n != 5 {
		t.Fatalf("after the lease ran out another caller finishes: %d %v", n, err)
	}
	want := w.state()
	close(wake)
	if err := <-done; !errors.Is(err, errLeaseLost) {
		t.Fatalf("the stuck caller must be refused: %v", err)
	}
	if !reflect.DeepEqual(w.state(), want) || want.Token != "" {
		t.Fatalf("the stuck caller wrote: %+v", w.state())
	}
}
