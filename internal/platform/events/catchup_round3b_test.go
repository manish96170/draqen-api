package events

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/clock"
)

type hookClock struct {
	clock.Clock
	on func()
}

func (h hookClock) Now() time.Time {
	if h.on != nil {
		h.on()
	}
	return h.Clock.Now()
}

// Round 3, finding 3: if the pass finishes while the call decides to give it up, one atomic decision says who accounts: nothing is left counted as an orphan.
func TestAPassThatEndsWhileTheCallGivesUpLeavesNoOrphan(t *testing.T) {
	old := abandonGrace
	abandonGrace = 5 * time.Millisecond
	t.Cleanup(func() { abandonGrace = old })
	w := newWorld(t)
	w.addMany(1, 3, true)
	hung, hang := make(chan struct{}), make(chan struct{})
	w.onFeed = func(uuid.UUID) error {
		select {
		case <-hung:
		default:
			close(hung)
			<-hang
		}
		return nil
	}
	armed := make(chan struct{})
	w.d.cfg.Clock = hookClock{w.clk, func() {
		select {
		case <-armed: // the call is about to register the orphan: let the pass end first
			select {
			case <-hang:
			default:
				close(hang)
			}
			for i := 0; i < 2000 && w.d.limiter().inflight.Load() != 0; i++ {
				time.Sleep(time.Millisecond)
			}
		default:
		}
	}}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	go func() { <-hung; close(armed) }()
	_, _ = w.catchUp(ctx)
	if h := w.d.CatchUpHealth(); h.Orphans != 0 || h.InFlight != 0 {
		t.Fatalf("%+v", h)
	}
}

// Round 3, finding 2: the limit is per pool, by one injected limiter shared by its dispatchers; an orphan of one
// dispatcher refuses the others; an orphan older than ten minutes is reported as leaked, once.
func TestAnInjectedLimiterIsSharedAndADispatcherWithoutOneHasItsOwn(t *testing.T) {
	mk := func(l *CatchUpLimiter) *Dispatcher {
		x, err := NewDispatcher(DispatcherConfig{DB: &nilDB{}, Registry: NewConsumerRegistry(), Limiter: l})
		if err != nil {
			t.Fatal(err)
		}
		return x
	}
	own := NewCatchUpLimiter(1)
	a, b := mk(own), mk(own)
	if a.limiter() != own || b.limiter() != own {
		t.Fatal("an injected limiter is shared")
	}
	c, d := mk(nil), mk(nil)
	if c.limiter() == d.limiter() || c.limiter().limit != defaultMaxCatchUps {
		t.Fatal("without one a dispatcher bounds only itself")
	}
}

func TestAnOrphanOfOneDispatcherRefusesTheOthersAndALongOneIsReported(t *testing.T) {
	old := abandonGrace
	abandonGrace = 5 * time.Millisecond
	t.Cleanup(func() { abandonGrace = old })
	w := newWorld(t)
	w.d.cfg.Limiter = NewCatchUpLimiter(1)
	w.d2 = &Dispatcher{cfg: w.d.cfg, store: w, deliver: w.handle}
	w.addMany(1, 3, true)
	hung, hang := make(chan struct{}), make(chan struct{})
	w.onFeed = func(uuid.UUID) error {
		select {
		case <-hung:
		default:
			close(hung)
			<-hang
		}
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	_, _ = w.catchUp(ctx)
	<-hung
	if _, err := w.d2.catchStream(context.Background(), catchKey{queue: "other", ws: w.ws}); !errors.Is(err, ErrCatchUpBusy) {
		t.Fatalf("the other dispatcher shares the limit: %v", err)
	}
	if h := w.d2.CatchUpHealth(); h.Orphans != 1 || h.Leaked != 0 {
		t.Fatalf("%+v", h)
	}
	w.clk.Advance(orphanLeakAfter + time.Minute)
	if h := w.d2.CatchUpHealth(); h.Leaked != 1 {
		t.Fatalf("%+v", h)
	}
	_, _ = w.d2.catchStream(context.Background(), catchKey{queue: "other", ws: w.ws})
	_, _ = w.d2.catchStream(context.Background(), catchKey{queue: "other", ws: w.ws})
	if w.m.get("consumer_catchup_orphans_leaked_total") != 1 {
		t.Fatalf("reported %v times", w.m.get("consumer_catchup_orphans_leaked_total"))
	}
	close(hang)
}

// A pass that keeps failing further on never reaches its end, so the reread at the end would never come: the unrelayed rows it saw under its cursor are read
// again by position at the start of the next pass, delivered when relayed, and the tip moves up to the cursor. With more of them than are remembered the pass
// restarts at the tip instead.
func TestAPassThatKeepsFailingStillSeesRowsRelayedBelowItsCursor(t *testing.T) {
	for _, unrelayed := range []int{1, 150} {
		w := newWorld(t)
		w.addMany(1, unrelayed, false)
		w.addMany(unrelayed+1, unrelayed+2, true)
		w.add(unrelayed+3, true)
		w.onFeed = func(id uuid.UUID) error {
			if id == w.rows[unrelayed+3].id {
				return errBoom
			}
			return nil
		}
		for i := 0; i < 3; i++ {
			_, _ = w.catchUp(context.Background())
			w.clk.Advance(gapBackoffMax)
		}
		if s := w.state(); !s.Blocked || s.Tip != (Position{}) {
			t.Fatalf("%d: %+v", unrelayed, s)
		}
		for n := 1; n <= unrelayed; n++ {
			w.mark(n)
		}
		if _, err := w.catchUp(context.Background()); !errors.Is(err, errBoom) {
			t.Fatalf("%v", err)
		}
		for n := 1; n <= unrelayed+2; n++ {
			if w.effect(n) != 1 {
				t.Fatalf("%d unrelayed: row %d was not delivered while a later row keeps failing", unrelayed, n)
			}
		}
	}
}
