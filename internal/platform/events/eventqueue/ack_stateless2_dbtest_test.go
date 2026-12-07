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

// An unrelayed row below a delivered one blocks the durable tip; a restart (a new process) neither recreates the tip above it nor forgets the back-off,
// and once the row is relayed the next signal after the back-off hands it to the handler.
func TestAnUnrelayedRowBelowTheTipSurvivesARestartAndTheBackoff(t *testing.T) {
	e := startPG(t)
	ws, f, clk := uuid.New(), newFifo(), clock.Fake(time.Date(2026, 12, 7, 10, 0, 0, 0, time.UTC))
	seed(t, e.admin, ws, 1, 4, "events-index")
	if n, err := ackRelay(t, e.open(t), f, nil).Sweep(context.Background(), 0); err != nil || n != 4 {
		t.Fatalf("%d %v", n, err)
	}
	e.unmark(t, 2, false)
	out := f.delivered() // the transport has all four; only the mark of 2 is missing
	c := &qprobe{probe{name: "c"}, "events-index"}
	feed(t, selfCatching(t, e, clk, nil, c), []delivery{out[0], out[3]})
	if tip, cur, tok, next := e.catchState(t, ws); tip != 1 || cur != 1 || tok != "" || next != clk.Now().Add(2*time.Second).UnixMicro() {
		t.Fatalf("tip %d cursor %d token %q next %d", tip, cur, tok, next)
	}
	e.seenOnce(t, c, ws, 1, 3, 4)
	e.unmark(t, 2, true)
	restarted := selfCatching(t, e, clk, nil, c) // a new process, no memory
	feed(t, restarted, out[3:4])
	if n, err := restarted.CatchUp(context.Background(), events.CatchUpSignal{Queue: "events-index", Workspace: ws}); err != nil || n != 0 || c.seen[e.ids(t, ws)[1].String()] != 0 {
		t.Fatalf("the back-off survives a restart: %d %v", n, err)
	}
	clk.Advance(2 * time.Second)
	feed(t, restarted, out[3:4])
	e.seenOnce(t, c, ws, 1, 2, 3, 4)
	if tip, _, _, next := e.catchState(t, ws); tip != 4 || next != 0 {
		t.Fatalf("tip %d next %d", tip, next)
	}
}

// 2500 relayed rows, one of them lost by the transport: one call reads three pages of the real query and finds it.
func TestALargeStreamIsCaughtUpInPagesInOneCall(t *testing.T) {
	e := startPG(t)
	ws, f := uuid.New(), newFifo()
	seed(t, e.admin, ws, 1, 2500, "events-index")
	ids := e.ids(t, ws)
	f.lose = func(d string) bool { return d == ws.String()+":"+ids[2299].String()+":events-index" }
	if n, err := ackRelay(t, e.open(t), f, nil).Sweep(context.Background(), 0); err != nil || n != 2500 {
		t.Fatalf("%d %v", n, err)
	}
	out := f.delivered()
	c := &qprobe{probe{name: "c"}, "events-index"}
	d := selfCatching(t, e, nil, nil, c)
	feed(t, d, []delivery{out[0], out[len(out)-1]})
	e.seenOnce(t, c, ws, 1, 2300, 2500)
	if len(c.seen) != 2500 {
		t.Fatalf("%d events handled", len(c.seen))
	}
	if tip, cur, _, _ := e.catchState(t, ws); tip != 2500 || cur != 2500 {
		t.Fatalf("tip %d cursor %d", tip, cur)
	}
}

// Two processes and four callers each over one stream: the lease lets one read at a time, and every row is handled once.
func TestConcurrentCallersOfTwoProcessesHandleEachRowOnce(t *testing.T) {
	e := startPG(t)
	ws, f := uuid.New(), newFifo()
	seed(t, e.admin, ws, 1, 120, "events-index")
	if n, err := ackRelay(t, e.open(t), f, nil).Sweep(context.Background(), 0); err != nil || n != 120 {
		t.Fatalf("%d %v", n, err)
	}
	c := &qprobe{probe{name: "c"}, "events-index"}
	var wg sync.WaitGroup
	for _, d := range []*events.Dispatcher{selfCatching(t, e, nil, nil, c), selfCatching(t, e, nil, nil, c)} {
		for i := 0; i < 4; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				if _, err := d.CatchUp(context.Background(), events.CatchUpSignal{Queue: "events-index", Workspace: ws}); err != nil {
					t.Error(err)
				}
			}()
		}
	}
	wg.Wait()
	if len(c.seen) != 120 {
		t.Fatalf("%d events handled", len(c.seen))
	}
	for id, n := range c.seen {
		if n != 1 {
			t.Fatalf("event %s handled %d times", id, n)
		}
	}
	if tip, _, tok, _ := e.catchState(t, ws); tip != 120 || tok != "" {
		t.Fatalf("tip %d token %q", tip, tok)
	}
}

// A holder that died keeps the stream until its lease runs out (a caller is turned away and marks the stream for a second read), not longer.
func TestACrashedHoldersLeaseEndsByItself(t *testing.T) {
	e := startPG(t)
	ws, f, clk := uuid.New(), newFifo(), clock.Fake(time.Date(2026, 12, 7, 10, 0, 0, 0, time.UTC))
	seed(t, e.admin, ws, 1, 3, "events-index")
	if _, err := ackRelay(t, e.open(t), f, nil).Sweep(context.Background(), 0); err != nil {
		t.Fatal(err)
	}
	until := clk.Now().Add(30 * time.Second).UnixMicro()
	if _, err := e.admin.Exec(context.Background(), `INSERT INTO outbox_relay_state (relay_name, topics, last_relayed_ref) VALUES ('catchup:events-index:' || $1::text, '{}',
 jsonb_build_object('token', 'dead-process', 'until', $2::bigint))`, ws, until); err != nil {
		t.Fatal(err)
	}
	c := &qprobe{probe{name: "c"}, "events-index"}
	d := selfCatching(t, e, clk, nil, c)
	sig := events.CatchUpSignal{Queue: "events-index", Workspace: ws}
	if n, err := d.CatchUp(context.Background(), sig); err != nil || n != 0 || len(c.seen) != 0 {
		t.Fatalf("a live lease keeps the call out: %d %v", n, err)
	}
	var rerun bool
	if err := e.admin.QueryRow(context.Background(), `SELECT coalesce((last_relayed_ref->>'rerun')::boolean, false) FROM outbox_relay_state WHERE relay_name = 'catchup:events-index:' || $1::text`, ws).Scan(&rerun); err != nil || !rerun {
		t.Fatalf("the turned away caller must mark the stream: %v %v", rerun, err)
	}
	clk.Advance(31 * time.Second)
	if n, err := d.CatchUp(context.Background(), sig); err != nil || n != 3 {
		t.Fatalf("%d %v", n, err)
	}
	if tip, _, tok, _ := e.catchState(t, ws); tip != 3 || tok != "" {
		t.Fatalf("tip %d token %q", tip, tok)
	}
}

// An unrelayed row blocks the tip for one hour and is then given up and counted; before that, never.
func TestAnUnrelayedRowIsGivenUpAfterAnHourOnPostgres(t *testing.T) {
	e := startPG(t)
	ws, f, clk, m := uuid.New(), newFifo(), clock.Fake(time.Date(2026, 12, 7, 10, 0, 0, 0, time.UTC)), &metrics{}
	seed(t, e.admin, ws, 1, 3, "events-index")
	if _, err := ackRelay(t, e.open(t), f, nil).Sweep(context.Background(), 0); err != nil {
		t.Fatal(err)
	}
	e.unmark(t, 2, false)
	c := &qprobe{probe{name: "c"}, "events-index"}
	d := selfCatching(t, e, clk, m, c)
	sig := events.CatchUpSignal{Queue: "events-index", Workspace: ws}
	for i := 0; i < 70; i++ { // a minute apart: always past the back-off
		if _, err := d.CatchUp(context.Background(), sig); err != nil {
			t.Fatal(err)
		}
		tip, _, _, _ := e.catchState(t, ws)
		if clk.Now().Sub(time.Date(2026, 12, 7, 10, 0, 0, 0, time.UTC)) <= time.Hour && (tip != 1 || m.get("consumer_catchup_unresolved_total") != 0) {
			t.Fatalf("given up after %d minutes: tip %d", i, tip)
		}
		clk.Advance(time.Minute)
	}
	if tip, _, _, _ := e.catchState(t, ws); tip != 3 || m.get("consumer_catchup_unresolved_total") != 1 {
		t.Fatalf("tip %d, unresolved %v", tip, m.get("consumer_catchup_unresolved_total"))
	}
}
