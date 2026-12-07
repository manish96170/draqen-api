//go:build dbtest

package eventqueue_test

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/events"
)

func relayAll(t *testing.T, e env, f *fifoSQS, ws uuid.UUID, n int) {
	t.Helper()
	seed(t, e.admin, ws, 1, n, "events-index")
	if got, err := ackRelay(t, e.open(t), f, nil).Sweep(context.Background(), 0); err != nil || got != n {
		t.Fatalf("%d %v", got, err)
	}
}

// Round 1, finding 1: the first pass never skips a row, however long ago it was relayed. Event 2 was relayed 49 hours ago, the transport lost it and nobody
// handled it; it is handled, the tip passes it only then, and the replay is counted.
func TestAnOldRelayedRowThatWasNeverHandledIsNotSkipped(t *testing.T) {
	e := startPG(t)
	ws, f, m := uuid.New(), newFifo(), &metrics{}
	relayAll(t, e, f, ws, 3)
	if _, err := e.admin.Exec(context.Background(), "UPDATE outbox SET relayed_at = now() - interval '49 hours', created_at = now() - interval '49 hours' WHERE sync_id = 2"); err != nil {
		t.Fatal(err)
	}
	out := f.delivered()
	c := &qprobe{probe{name: "c"}, "events-index"}
	feed(t, selfCatching(t, e, nil, m, c), []delivery{out[0], out[2]})
	e.seenOnce(t, c, ws, 1, 2, 3)
	if tip, _, _, _ := e.catchState(t, ws); tip != 3 || m.get("consumer_catchup_bootstrap_replayed_total") != 3 {
		t.Fatalf("tip %d, replayed %v", tip, m.get("consumer_catchup_bootstrap_replayed_total"))
	}
}

// Round 1, finding 4: when deliveries stop, CatchUpDue serves the stream the durable state says is pending, after its back-off, and nothing else.
func TestCatchUpDueFinishesPendingWorkWhenDeliveriesStop(t *testing.T) {
	e := startPG(t)
	ws, f, clk := uuid.New(), newFifo(), clock.Fake(time.Date(2026, 12, 7, 10, 0, 0, 0, time.UTC))
	relayAll(t, e, f, ws, 3)
	e.unmark(t, 2, false)
	out := f.delivered()
	c := &qprobe{probe{name: "c"}, "events-index"}
	d := selfCatching(t, e, clk, nil, c)
	feed(t, d, []delivery{out[0], out[2]})
	e.unmark(t, 2, true) // relayed; the stream sees no further delivery
	if n, err := d.CatchUpDue(context.Background(), 10); err != nil || n != 0 || c.seen[e.ids(t, ws)[1].String()] != 0 {
		t.Fatalf("inside the back-off: %d %v", n, err)
	}
	clk.Advance(2 * time.Second)
	if n, err := d.CatchUpDue(context.Background(), 10); err != nil || n != 1 {
		t.Fatalf("%d %v", n, err)
	}
	e.seenOnce(t, c, ws, 1, 2, 3)
	if tip, _, _, next := e.catchState(t, ws); tip != 3 || next != 0 {
		t.Fatalf("tip %d next %d", tip, next)
	}
	if n, err := d.CatchUpDue(context.Background(), 10); err != nil || n != 0 {
		t.Fatalf("a finished stream is not run: %d %v", n, err)
	}
}

// hangProbe is a consumer whose handler ignores its context until released.
type hangProbe struct {
	*qprobe
	on      uuid.UUID
	hung    chan struct{}
	release chan struct{}
	once    sync.Once
}

func (h *hangProbe) Handle(ctx context.Context, env events.Envelope) error {
	if env.ID == h.on {
		h.once.Do(func() { close(h.hung); <-h.release })
	}
	return h.qprobe.Handle(ctx, env)
}

// Round 1, finding 3 on PostgreSQL: a handler that ignores its context holds the pass, not the call. The call returns by its deadline with the lease released
// and the back-off started; the pass feeds nothing more; CatchUpDue finishes the rest after the back-off.
func TestAHungHandlerCannotHangTheCallOnPostgres(t *testing.T) {
	e := startPG(t)
	ws, f, clk, m := uuid.New(), newFifo(), clock.Fake(time.Date(2026, 12, 7, 10, 0, 0, 0, time.UTC)), &metrics{}
	relayAll(t, e, f, ws, 5)
	ids := e.ids(t, ws)
	h := &hangProbe{qprobe: &qprobe{probe{name: "c"}, "events-index"}, on: ids[2], hung: make(chan struct{}), release: make(chan struct{})}
	d := ackDispatcherAt(t, e, clk, nil, m, h)
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	start := time.Now()
	_, err := d.CatchUp(ctx, events.CatchUpSignal{Queue: "events-index", Workspace: ws})
	if err == nil || time.Since(start) > 10*time.Second {
		t.Fatalf("the call must return by its deadline with an error: %v after %v", err, time.Since(start))
	}
	<-h.hung
	if _, _, tok, next := e.catchState(t, ws); tok != "" || next != clk.Now().Add(2*time.Second).UnixMicro() || m.get("consumer_catchup_abandoned_total") != 1 {
		t.Fatalf("token %q next %d", tok, next)
	}
	close(h.release)
	time.Sleep(300 * time.Millisecond)
	h.mu.Lock()
	fed := h.seen[ids[3].String()] + h.seen[ids[4].String()]
	h.mu.Unlock()
	if fed != 0 {
		t.Fatal("the abandoned pass must not feed more rows")
	}
	clk.Advance(2 * time.Second)
	if n, err := d.CatchUpDue(context.Background(), 10); err != nil || n != 1 {
		t.Fatalf("%d %v", n, err)
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	e.seenOnce(t, h.qprobe, ws, 1, 2, 4, 5) // 3 ran twice in the probe: the first run was the hung one, whose transaction could not commit
	if scalar[int](t, e.admin, "SELECT count(*) FROM consumer_inbox WHERE consumer = 'c'") != 5 {
		t.Fatal("every event has exactly one committed claim")
	}
}
