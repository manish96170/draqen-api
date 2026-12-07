//go:build dbtest

package eventqueue_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/events"
)

// failProbe is a consumer whose handler fails persistently for one event.
type failProbe struct {
	*qprobe
	on uuid.UUID
}

func (f *failProbe) Handle(ctx context.Context, env events.Envelope) error {
	if env.ID == f.on {
		return errors.New("handler is down")
	}
	return f.qprobe.Handle(ctx, env)
}

// Round 3, finding 1 on PostgreSQL: an abandoned row relayed after 23 hours is delivered by the next pass even though a later row's handler has failed every pass
// since, and the 24 hour limit passed in between.
func TestAnAbandonedRowIsDeliveredWhileALaterRowKeepsFailingOnPostgres(t *testing.T) {
	e := startPG(t)
	ws, f, start := uuid.New(), newFifo(), time.Date(2026, 12, 7, 10, 0, 0, 0, time.UTC)
	clk := clock.Fake(start)
	relayAll(t, e, f, ws, 4)
	ids := e.ids(t, ws)
	e.unmark(t, 2, false)
	c := &failProbe{&qprobe{probe{name: "c"}, "events-index"}, ids[3]}
	d := ackDispatcherAt(t, e, clk, nil, nil, c)
	sig := events.CatchUpSignal{Queue: "events-index", Workspace: ws}
	for clk.Now().Sub(start) <= 61*time.Minute {
		_, _ = d.CatchUp(context.Background(), sig)
		clk.Advance(time.Minute)
	}
	for i := 0; i < 23*2; i++ { // the gap is recorded; 23 hours of passes that fail at row 4
		clk.Advance(30 * time.Minute)
		_, _ = d.CatchUpDue(context.Background(), 10)
	}
	e.unmark(t, 2, true)
	clk.Advance(2 * time.Hour)
	if _, err := d.CatchUpDue(context.Background(), 10); err == nil {
		t.Fatal("row 4 still fails the pass")
	}
	if c.seen[ids[1].String()] != 1 || c.seen[ids[3].String()] != 0 {
		t.Fatalf("the abandoned row must be delivered first: %v", c.seen)
	}
}

// Round 3, finding 2 on PostgreSQL: two dispatchers sharing one limiter share the limit: an orphan of one refuses the other.
func TestDispatchersOnOnePoolShareTheCatchUpLimit(t *testing.T) {
	e := startPG(t)
	d0, err := db.Open(context.Background(), db.Config{Mode: db.ModePG, Profile: db.ProfileWorker, AppDSN: e.app, SystemDSN: e.sys, PoolMax: 4, ConnectTimeout: 5 * time.Second}, clock.System())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(d0.Close)
	f, clk := newFifo(), clock.Fake(time.Date(2026, 12, 7, 10, 0, 0, 0, time.UTC))
	wsA, wsB := uuid.New(), uuid.New()
	relayAll(t, e, f, wsA, 3)
	seed(t, e.admin, wsB, 1, 2, "events-index")
	h := &hangProbe{qprobe: &qprobe{probe{name: "c"}, "events-index"}, on: e.ids(t, wsA)[1], hung: make(chan struct{}), release: make(chan struct{})}
	lim := events.NewCatchUpLimiter(1) // one per pool, built by the composition root
	mk := func() *events.Dispatcher {
		d, err := events.NewDispatcher(events.DispatcherConfig{DB: d0, Registry: sealed(t, h), Clock: clk, Limiter: lim})
		if err != nil {
			t.Fatal(err)
		}
		return d
	}
	d1, d2 := mk(), mk()
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	if _, err := d1.CatchUp(ctx, events.CatchUpSignal{Queue: "events-index", Workspace: wsA}); err == nil {
		t.Fatal("the call must give up on the hung handler")
	}
	<-h.hung
	if _, err := d2.CatchUp(context.Background(), events.CatchUpSignal{Queue: "events-index", Workspace: wsB}); !errors.Is(err, events.ErrCatchUpBusy) {
		t.Fatalf("the other dispatcher of the pool must be refused: %v", err)
	}
	if hl := d2.CatchUpHealth(); hl.Orphans != 1 || hl.InFlight != 1 {
		t.Fatalf("%+v", hl)
	}
	close(h.release)
	for i := 0; i < 400 && d2.CatchUpOrphans() != 0; i++ {
		time.Sleep(10 * time.Millisecond)
	}
}
