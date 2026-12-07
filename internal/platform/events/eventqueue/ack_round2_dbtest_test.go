//go:build dbtest

package eventqueue_test

import (
	"context"
	"errors"
	"strconv"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/events"
)

// Round 2, finding 1: the one hour expiry stays, but it leaves durable evidence (the abandoned position in the state row, a counter) and a row relayed later is
// still handled by CatchUpDue.
func TestAnAbandonedRowRelayedLaterIsHandledOnPostgres(t *testing.T) {
	e := startPG(t)
	ws, f, m := uuid.New(), newFifo(), &metrics{}
	start := time.Date(2026, 12, 7, 10, 0, 0, 0, time.UTC)
	clk := clock.Fake(start)
	relayAll(t, e, f, ws, 3)
	e.unmark(t, 2, false)
	c := &qprobe{probe{name: "c"}, "events-index"}
	d := selfCatching(t, e, clk, m, c)
	sig := events.CatchUpSignal{Queue: "events-index", Workspace: ws}
	for i := 0; i < 200 && !(clk.Now().Sub(start) > time.Hour && e.gapCount(t, ws) > 0); i++ { // the expiry applies at the end of a pass that read from the tip
		if _, err := d.CatchUp(context.Background(), sig); err != nil {
			t.Fatal(err)
		}
		if clk.Now().Sub(start) > time.Hour && e.gapCount(t, ws) > 0 {
			break
		}
		clk.Advance(time.Minute)
	}
	var gaps int
	if err := e.admin.QueryRow(context.Background(), `SELECT coalesce(jsonb_array_length(last_relayed_ref->'gaps'), 0) FROM outbox_relay_state WHERE relay_name = 'catchup:events-index:' || $1::text`, ws).Scan(&gaps); err != nil || gaps != 1 || m.get("consumer_catchup_unresolved_total") != 1 {
		t.Fatalf("gaps %d %v, unresolved %v", gaps, err, m.get("consumer_catchup_unresolved_total"))
	}
	if tip, _, _, _ := e.catchState(t, ws); tip != 3 {
		t.Fatalf("tip %d", tip)
	}
	e.unmark(t, 2, true)
	clk.Advance(2 * time.Minute)
	if n, err := d.CatchUpDue(context.Background(), 10); err != nil || n != 1 {
		t.Fatalf("%d %v", n, err)
	}
	e.seenOnce(t, c, ws, 1, 2, 3)
	if err := e.admin.QueryRow(context.Background(), `SELECT coalesce(jsonb_array_length(last_relayed_ref->'gaps'), 0) FROM outbox_relay_state WHERE relay_name = 'catchup:events-index:' || $1::text`, ws).Scan(&gaps); err != nil || gaps != 0 || m.get("consumer_catchup_recovered_total") != 1 {
		t.Fatalf("gaps %d %v", gaps, err)
	}
}

// Round 2, finding 2: with limit 1, a stream that stays due without a back-off cannot starve a retry whose back-off elapsed: the longest waiting goes first.
func TestCatchUpDueWithLimitOneServesBothStreams(t *testing.T) {
	e := startPG(t)
	clk := clock.Fake(time.Date(2026, 12, 7, 10, 0, 0, 0, time.UTC))
	now := clk.Now().UnixMicro()
	f := newFifo()
	wsX, wsY := uuid.New(), uuid.New()
	relayAll(t, e, f, wsX, 2)
	seed(t, e.admin, wsY, 1, 2, "events-index")
	if _, err := ackRelay(t, e.open(t), f, nil).Sweep(context.Background(), 0); err != nil {
		t.Fatal(err)
	}
	put := func(ws uuid.UUID, doc string) {
		if _, err := e.admin.Exec(context.Background(), `INSERT INTO outbox_relay_state (relay_name, topics, last_relayed_ref) VALUES ('catchup:events-index:' || $1::text, '{}', $2::jsonb)`, ws, doc); err != nil {
			t.Fatal(err)
		}
	}
	put(wsX, `{"boot":true,"due":true,"last":`+strconv.FormatInt(now, 10)+`}`)                                                       // unfinished, no back-off, served just now
	put(wsY, `{"boot":true,"due":true,"next_at":`+strconv.FormatInt(now-1, 10)+`,"last":`+strconv.FormatInt(now-60_000_000, 10)+`}`) // a retry whose back-off elapsed a minute ago
	c := &qprobe{probe{name: "c"}, "events-index"}
	d := selfCatching(t, e, clk, nil, c)
	if n, err := d.CatchUpDue(context.Background(), 1); err != nil || n != 1 {
		t.Fatalf("%d %v", n, err)
	}
	handled := func(ws uuid.UUID) int {
		n := 0
		for _, id := range e.ids(t, ws) {
			n += c.seen[id.String()]
		}
		return n
	}
	if handled(wsY) != 2 || handled(wsX) != 0 {
		t.Fatalf("the stream that waited longest goes first: Y %d, X %d", handled(wsY), handled(wsX))
	}
	if n, err := d.CatchUpDue(context.Background(), 1); err != nil || n != 1 || handled(wsX) != 2 {
		t.Fatalf("the second call serves the other stream: %d %v", n, err)
	}
}

// Round 2, finding 3: with a two connection pool and one slot, a hung handler keeps its connection and its slot after the call gave up on it; a pass on another
// workspace is refused at once instead of waiting for the pool, released with its back-off, and runs when the handler has returned.
func TestHungHandlersCannotStallOtherWorkspacesWithASmallPool(t *testing.T) {
	e := startPG(t)
	d0, err := db.Open(context.Background(), db.Config{Mode: db.ModePG, Profile: db.ProfileWorker, AppDSN: e.app, SystemDSN: e.sys, PoolMax: 2, ConnectTimeout: 5 * time.Second}, clock.System())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(d0.Close)
	f, clk, m := newFifo(), clock.Fake(time.Date(2026, 12, 7, 10, 0, 0, 0, time.UTC)), &metrics{}
	wsA, wsB := uuid.New(), uuid.New()
	relayAll(t, e, f, wsA, 3)
	seed(t, e.admin, wsB, 1, 2, "events-index")
	if _, err := ackRelay(t, e.open(t), f, nil).Sweep(context.Background(), 0); err != nil {
		t.Fatal(err)
	}
	h := &hangProbe{qprobe: &qprobe{probe{name: "c"}, "events-index"}, on: e.ids(t, wsA)[1], hung: make(chan struct{}), release: make(chan struct{})}
	d, err := events.NewDispatcher(events.DispatcherConfig{DB: d0, Registry: sealed(t, h), Clock: clk, Metrics: m, MaxCatchUps: 1})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	if _, err := d.CatchUp(ctx, events.CatchUpSignal{Queue: "events-index", Workspace: wsA}); err == nil {
		t.Fatal("the call must give up on the hung handler")
	}
	<-h.hung
	start := time.Now()
	if _, err := d.CatchUp(context.Background(), events.CatchUpSignal{Queue: "events-index", Workspace: wsB}); !errors.Is(err, events.ErrCatchUpBusy) || time.Since(start) > 5*time.Second {
		t.Fatalf("a full process refuses at once: %v after %v", err, time.Since(start))
	}
	if d.CatchUpOrphans() != 1 || m.get("consumer_catchup_rejected_total") != 1 {
		t.Fatalf("orphans %d", d.CatchUpOrphans())
	}
	if _, _, tok, next := e.catchState(t, wsB); tok != "" || next == 0 {
		t.Fatalf("token %q next %d", tok, next)
	}
	close(h.release)
	for i := 0; i < 400 && d.CatchUpOrphans() != 0; i++ {
		time.Sleep(10 * time.Millisecond)
	}
	clk.Advance(2 * time.Second)
	if _, err := d.CatchUp(context.Background(), events.CatchUpSignal{Queue: "events-index", Workspace: wsB}); err != nil {
		t.Fatal(err)
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	e.seenOnce(t, h.qprobe, wsB, 1, 2)
}
