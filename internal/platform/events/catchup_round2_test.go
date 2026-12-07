package events

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
)

// expire drives a stream with row 1 unrelayed (rows 2 and 3 relayed) past the one hour expiry.
func expire(t *testing.T, w *world) {
	t.Helper()
	w.add(1, false)
	w.addMany(2, 3, true)
	for w.clk.Now().Sub(t0) <= gapMaxAge+time.Minute {
		if _, err := w.catchUp(context.Background()); err != nil {
			t.Fatal(err)
		}
		w.clk.Advance(time.Minute)
	}
	if _, err := w.catchUp(context.Background()); err != nil {
		t.Fatal(err)
	}
}

// Round 2, finding 1: the expiry stays, but it is explicit and recoverable. The abandoned position is recorded in the durable state and counted; the stream stays
// due at a slow pace; a row relayed later, with no delivery to say so, is handled by CatchUpDue.
func TestAnAbandonedRowRelayedLaterIsStillHandled(t *testing.T) {
	w := newWorld(t)
	expire(t, w)
	s := w.state()
	if s.Tip != pos(3) || len(s.Gaps) != 1 || s.Gaps[0].Pos != pos(1) || !s.Due || w.m.get("consumer_catchup_unresolved_total") != 1 || w.m.get("consumer_catchup_abandoned_rows_total") != 1 {
		t.Fatalf("the expiry must leave durable evidence and stay due: %+v", s)
	}
	w.mark(1)
	if n, _ := w.d.CatchUpDue(context.Background(), 10); n != 0 {
		t.Fatal("rechecks are paced")
	}
	w.clk.Advance(gapRecheck)
	if n, err := w.d.CatchUpDue(context.Background(), 10); err != nil || n != 1 || w.effect(1) != 1 {
		t.Fatalf("%d %v", n, err)
	}
	if s := w.state(); len(s.Gaps) != 0 || s.Due || w.m.get("consumer_catchup_recovered_total") != 1 {
		t.Fatalf("%+v", s)
	}
}

func TestAnAbandonedPositionIsForgottenAfterTheKeepLimit(t *testing.T) {
	w := newWorld(t)
	expire(t, w)
	w.clk.Advance(gapKeep)
	if _, err := w.d.CatchUpDue(context.Background(), 10); err != nil {
		t.Fatal(err)
	}
	if s := w.state(); len(s.Gaps) != 0 || s.Due || w.m.get("consumer_catchup_abandoned_forgotten_total") != 1 {
		t.Fatalf("%+v", s)
	}
}

func TestAbandonedPositionsAreBounded(t *testing.T) {
	w := newWorld(t)
	w.addMany(1, 150, false)
	w.addMany(151, 152, true)
	for w.clk.Now().Sub(t0) <= gapMaxAge+time.Minute {
		_, _ = w.catchUp(context.Background())
		w.clk.Advance(time.Minute)
	}
	_, _ = w.catchUp(context.Background())
	if s := w.state(); len(s.Gaps) != maxGapRows || w.m.get("consumer_catchup_abandoned_overflow_total") != 50 {
		t.Fatalf("%d gaps, overflow %v", len(s.Gaps), w.m.get("consumer_catchup_abandoned_overflow_total"))
	}
}

// Round 2, finding 2: CatchUpDue serves the stream that has waited longest first, so a stream that stays due with no back-off cannot starve an elapsed retry.
func TestCatchUpDueServesTheLongestWaitingStreamFirst(t *testing.T) {
	w := newWorld(t)
	w.addMany(1, 2, true)
	x, y := catchKey{queue: "x", ws: w.ws}, catchKey{queue: "y", ws: w.ws}
	now := w.clk.Now().UnixMicro()
	w.mu.Lock()
	w.states[x] = &catchState{Due: true, Last: now}                                                        // unfinished, no back-off, served just now
	w.states[y] = &catchState{Due: true, NextAt: now - 1, Last: now - int64(time.Minute/time.Microsecond)} // a retry whose back-off elapsed
	w.mu.Unlock()
	last := func(k catchKey) int64 { w.mu.Lock(); defer w.mu.Unlock(); return w.states[k].Last }
	if n, err := w.d.CatchUpDue(context.Background(), 1); err != nil || n != 1 || last(y) != now || last(x) != now {
		t.Fatalf("the retry must go first: %d %v", n, err)
	}
	w.mu.Lock()
	yDue := w.states[y].Due
	w.mu.Unlock()
	if n, err := w.d.CatchUpDue(context.Background(), 1); err != nil || n != 1 || yDue {
		t.Fatalf("both streams are served with limit 1: %d %v", n, err)
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.states[x].Due {
		t.Fatal("the second call must serve the other stream")
	}
}

// Round 2, finding 3: hung handlers cannot take the process over. With one slot, an abandoned pass whose handler still runs keeps it: another stream's pass is
// refused at once (no waiting on a connection), released with its back-off, and runs when the handler has returned.
func TestHungHandlersAreBulkheaded(t *testing.T) {
	old := abandonGrace
	abandonGrace = 10 * time.Millisecond
	t.Cleanup(func() { abandonGrace = old })
	w := newWorld(t)
	w.d.cfg.MaxCatchUps = 1
	w.addMany(1, 3, true)
	hung, hang := make(chan struct{}), make(chan struct{})
	var once sync.Once
	w.onFeed = func(uuid.UUID) error { once.Do(func() { close(hung); <-hang }); return nil }
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()
	if _, err := w.catchUp(ctx); !errors.Is(err, errAbandoned) {
		t.Fatalf("%v", err)
	}
	<-hung
	b := catchKey{queue: "other", ws: w.ws}
	start := time.Now()
	if _, err := w.d.catchStream(context.Background(), b); !errors.Is(err, ErrCatchUpBusy) || time.Since(start) > 2*time.Second {
		t.Fatalf("a full process must refuse at once: %v", err)
	}
	if o := w.d.CatchUpOrphans(); o != 1 {
		t.Fatalf("%d orphans", o)
	}
	if s := w.states[b]; s.Token != "" || s.NextAt == 0 || w.m.get("consumer_catchup_rejected_total") != 1 {
		t.Fatalf("a refused pass is released with its back-off: %+v", s)
	}
	close(hang)
	for i := 0; i < 500 && (w.d.CatchUpOrphans() != 0 || w.d.limiter().inflight.Load() != 0); i++ {
		time.Sleep(5 * time.Millisecond)
	}
	if w.d.CatchUpOrphans() != 0 || w.d.limiter().inflight.Load() != 0 {
		t.Fatal("slots must be freed when the handler returns")
	}
	w.clk.Advance(gapBackoff)
	if _, err := w.d.catchStream(context.Background(), b); err != nil {
		t.Fatalf("%v", err)
	}
}
