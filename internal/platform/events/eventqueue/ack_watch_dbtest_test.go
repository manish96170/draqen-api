//go:build dbtest

package eventqueue_test

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/events"
	"github.com/manish96170/draqen-api/internal/platform/queue"
)

// noPrev rewrites a delivery as the first event of a relay batch: the position hint without its predecessor.
func noPrev(t *testing.T, d delivery) delivery {
	t.Helper()
	m, err := queue.DecodeSQSBody(d.queue, d.e.Body)
	if err != nil {
		t.Fatal(err)
	}
	var body map[string]json.RawMessage
	var pos map[string]json.RawMessage
	_ = json.Unmarshal(m.Payload, &body)
	_ = json.Unmarshal(body["pos"], &pos)
	delete(pos, "prev")
	body["pos"], _ = json.Marshal(pos)
	m.Payload, _ = json.Marshal(body)
	raw := map[string]any{}
	_ = json.Unmarshal([]byte(d.e.Body), &raw)
	raw["payload"] = json.RawMessage(m.Payload)
	d.e.Body = string(marshalBody(raw))
	return d
}

func marshalBody(v any) []byte { b, _ := json.Marshal(v); return b }

type watchRig struct {
	e    env
	ws   uuid.UUID
	ids  []uuid.UUID
	f    *fifoSQS
	m    *metrics
	clk  *clock.FakeClock
	c    *qprobe
	d    *events.Dispatcher
	sigs []events.CatchUpSignal
}

// rig seeds n rows of the ungrouped queue events-index, relays them all, then leaves the rows in unmarked in flight (relayed_at NULL).
func newRig(t *testing.T, n int, unmarked ...int) *watchRig {
	t.Helper()
	r := &watchRig{e: startPG(t), ws: uuid.New(), f: newFifo(), m: &metrics{}, clk: clock.Fake(time.Date(2026, 12, 7, 10, 0, 0, 0, time.UTC))}
	seed(t, r.e.admin, r.ws, 1, n, "events-index")
	r.ids = r.e.ids(t, r.ws)
	if m, err := ackRelay(t, r.e.open(t), r.f, nil).Sweep(context.Background(), 0); err != nil || m != n {
		t.Fatalf("%d %v", m, err)
	}
	for _, u := range unmarked {
		r.setMarked(t, u, false)
	}
	r.c = &qprobe{probe{name: "c"}, "events-index"}
	r.d = ackDispatcherAt(t, r.e, r.clk, func(ctx context.Context, s events.CatchUpSignal) {
		r.sigs = append(r.sigs, s)
		if _, err := r.d.CatchUp(ctx, s); err != nil {
			t.Error(err)
		}
	}, r.m, r.c)
	return r
}

func (r *watchRig) setMarked(t *testing.T, n int, on bool) {
	t.Helper()
	sql := "UPDATE outbox SET relayed_at = NULL WHERE sync_id = $1"
	if on {
		sql = "UPDATE outbox SET relayed_at = now() WHERE sync_id = $1"
	}
	if _, err := r.e.admin.Exec(context.Background(), sql, n); err != nil {
		t.Fatal(err)
	}
}

func (r *watchRig) once(t *testing.T, ns ...int) {
	t.Helper()
	for _, n := range ns {
		if r.c.seen[r.ids[n-1].String()] != 1 {
			t.Fatalf("event %d handled %d times", n, r.c.seen[r.ids[n-1].String()])
		}
	}
}

// Reviewer scenario A: 3 (prev 2) opens a gap while 2 is unmarked, then 2 arrives as the first event of its batch (no prev). The late arrival closes the
// gap at once (nothing is burnt) and a later real gap (5 unmarked, 6 prev 5) is signalled and recovered.
func TestAReorderedPredecessorWithoutPrevClosesTheGapAndALaterGapStillSignals(t *testing.T) {
	r := newRig(t, 6, 2, 5)
	out := r.f.delivered()
	feed(t, r.d, []delivery{out[0], out[2]})
	if len(r.sigs) != 1 || r.c.seen[r.ids[1].String()] != 0 {
		t.Fatalf("%+v", r.sigs)
	}
	r.setMarked(t, 2, true)
	feed(t, r.d, []delivery{noPrev(t, out[1])})
	if len(r.sigs) != 2 || r.sigs[1].Reason != events.ReasonReorder {
		t.Fatalf("the late event must raise a catch-up at once: %+v", r.sigs)
	}
	feed(t, r.d, out[5:6]) // 6 with prev 5 (5 is unmarked)
	if len(r.sigs) != 3 || r.sigs[2].From.SyncID != 3 || r.m.get("consumer_catchup_unresolved_total") != 0 {
		t.Fatalf("a later real gap must signal: %+v", r.sigs)
	}
	r.setMarked(t, 5, true)
	r.clk.Advance(5 * time.Second)
	feed(t, r.d, out[5:6])
	r.once(t, 1, 2, 3, 5, 6)
}

// Reviewer scenario B: 1 then 4 (prev 3). The catch-up sees the marked 3 but 2 exists unmarked and has not arrived: the tip may not pass it, so after 2 is
// marked the retry starts at 1 and 2 is handled.
func TestAnUnmarkedRowBelowAMarkedOneBlocksTheTipUntilItIsMarked(t *testing.T) {
	r := newRig(t, 4, 2)
	out := r.f.delivered() // 1, 2, 3, 4 (2 was sent, only its mark is missing)
	feed(t, r.d, []delivery{out[0], out[3]})
	if len(r.sigs) != 1 || r.sigs[0].From.SyncID != 1 || r.c.seen[r.ids[2].String()] != 1 || r.c.seen[r.ids[1].String()] != 0 {
		t.Fatalf("%+v", r.sigs)
	}
	r.setMarked(t, 2, true)
	r.clk.Advance(5 * time.Second)
	feed(t, r.d, out[3:4])
	if len(r.sigs) != 2 || r.sigs[1].From.SyncID != 1 {
		t.Fatalf("the retry must start at 1: %+v", r.sigs)
	}
	r.once(t, 1, 2, 3, 4)
}
