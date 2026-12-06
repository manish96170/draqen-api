//go:build dbtest

package eventqueue_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/events"
	"github.com/manish96170/draqen-api/internal/platform/queue"
)

func ackDispatcher(t *testing.T, e env, on func(context.Context, events.CatchUpSignal), m *metrics, cs ...events.Consumer) *events.Dispatcher {
	t.Helper()
	cfg := events.DispatcherConfig{DB: e.open(t), Registry: sealed(t, cs...), OnCatchUp: on}
	if m != nil {
		cfg.Metrics = m
	}
	d, err := events.NewDispatcher(cfg)
	if err != nil {
		t.Fatal(err)
	}
	return d
}

type fenceDoc struct {
	Epoch  int64 `json:"epoch"`
	Queues map[string]struct {
		SyncID  int64     `json:"sync_id"`
		EventID uuid.UUID `json:"event_id"`
	} `json:"queues"`
}

func (e env) fenceDoc(t *testing.T, ws uuid.UUID) (d fenceDoc, leader *string) {
	t.Helper()
	l, ref := e.fence(t, ws)
	if err := json.Unmarshal([]byte(ref), &d); err != nil {
		t.Fatal(err)
	}
	return d, l
}

// The position fence row is claimed, the acknowledged rows are marked, the fence moves to the last acknowledged position and the lease is released;
// every message carries the workspace-namespaced dedupe id and a position hint that links to the previous event of the queue.
func TestAckedRelayHappyPath(t *testing.T) {
	e := startPG(t)
	ws := uuid.New()
	seed(t, e.admin, ws, 1, 5, "events-index")
	f, m := newFifo(), &metrics{}
	if n, err := ackRelay(t, e.open(t), f, m).Sweep(context.Background(), 0); err != nil || n != 5 {
		t.Fatalf("relayed %d, err %v", n, err)
	}
	ids := e.ids(t, ws)
	doc, leader := e.fenceDoc(t, ws)
	if leader != nil || doc.Epoch != 1 || doc.Queues["events-index"].SyncID != 5 || doc.Queues["events-index"].EventID != ids[4] {
		t.Fatalf("fence %+v leader %v", doc, leader)
	}
	if scalar[int](t, e.admin, "SELECT count(*) FROM outbox WHERE relayed_at IS NULL") != 0 || scalar[int](t, e.admin, "SELECT count(*) FROM outbox_relay_state WHERE relay_name = 'outbox'") != 0 {
		t.Fatal("rows must be marked, and the relay's own state row is not the fence")
	}
	out := f.delivered()
	for i, x := range out {
		mm, _ := queue.DecodeSQSBody(x.queue, x.e.Body)
		var r struct {
			Pos events.PosHint `json:"pos"`
		}
		_ = json.Unmarshal(mm.Payload, &r)
		if x.e.DedupeID != queue.DedupeID(mm) || !strings.HasPrefix(x.e.DedupeID, ws.String()+":") || r.Pos.SyncID != int64(i+1) {
			t.Fatalf("entry %d: %+v %+v", i, x.e, r.Pos)
		}
		if (i == 0) != (r.Pos.Prev == nil) || i > 0 && r.Pos.Prev.EventID != ids[i-1] {
			t.Fatalf("entry %d: bad prev link %+v", i, r.Pos.Prev)
		}
	}
}

// RULE: an unknown outcome is resent with the same dedupe id. Inside the window the consumer sees one delivery; beyond it the transport delivers
// twice and the inbox, which dedupes by event id, runs the handler once.
func TestUnknownOutcomeResendsWithTheSameDedupeID(t *testing.T) {
	for name, wait := range map[string]time.Duration{"inside the window": time.Minute, "beyond the window": 6 * time.Minute} {
		t.Run(name, func(t *testing.T) {
			e := startPG(t)
			ws := uuid.New()
			seed(t, e.admin, ws, 1, 5, "events-index")
			f, m := newFifo(), &metrics{}
			f.unsure = 1
			r := ackRelay(t, e.open(t), f, m)
			if n, err := r.Sweep(context.Background(), 0); err == nil || n != 0 {
				t.Fatalf("an unknown outcome relays nothing and is an error: %d %v", n, err)
			}
			if scalar[int](t, e.admin, "SELECT count(*) FROM outbox WHERE relayed_at IS NULL") != 5 || scalar[int](t, e.admin, "SELECT attempts FROM outbox WHERE sync_id = 1") != 1 {
				t.Fatal("no row may be marked, the head row records the failed attempt")
			}
			if doc, leader := e.fenceDoc(t, ws); leader != nil || len(doc.Queues) != 0 {
				t.Fatalf("the fence must not move: %+v %v", doc, leader)
			}
			f.clk.Advance(wait)
			e.clearBackoff(t)
			if n, err := r.Sweep(context.Background(), 0); err != nil || n != 5 {
				t.Fatalf("resend relayed %d, err %v", n, err)
			}
			uniq := map[string]bool{}
			for _, c := range f.calls {
				for _, id := range c {
					uniq[id] = true
				}
			}
			if len(f.calls) != 6 || f.calls[0][0] != f.calls[1][0] || len(uniq) != 5 {
				t.Fatalf("the resend must carry the same dedupe ids (the failed first send, then the five of the retry): %v", f.calls)
			}
			if got, want := len(f.delivered()), map[string]int{"inside the window": 5, "beyond the window": 6}[name]; got != want {
				t.Fatalf("transport deliveries %d, want %d", got, want)
			}
			c := &qprobe{probe{name: "c"}, "events-index"}
			feed(t, ackDispatcher(t, e, nil, nil, c), f.delivered())
			for _, id := range e.ids(t, ws) {
				if c.seen[id.String()] != 1 {
					t.Fatalf("event %s handled %d times", id, c.seen[id.String()])
				}
			}
			if m.get("relay_resend_total") != 1 {
				t.Fatalf("resend metric %v", m.get("relay_resend_total"))
			}
		})
	}
}

// Partial FIFO batch: the rejected entry and every row behind it stay unrelayed even though a later entry was accepted; the fence stops at the
// last acknowledged row; after the retry every event reaches the consumer once (the early accepted entry is absorbed by the dedupe id).
func TestPartialBatchFailureAdvancesOnlyToTheAckedPrefix(t *testing.T) {
	e := startPG(t)
	ws := uuid.New()
	seed(t, e.admin, ws, 1, 4, "events-rules")
	ids := e.ids(t, ws)
	f, m := newFifo(), &metrics{}
	f.reject = func(d string) bool { return strings.Contains(d, ids[2].String()) }
	r := ackRelay(t, e.open(t), f, m)
	if n, err := r.Sweep(context.Background(), 0); err == nil || n != 2 {
		t.Fatalf("relayed %d, err %v", n, err)
	}
	doc, _ := e.fenceDoc(t, ws)
	if scalar[int](t, e.admin, "SELECT count(*) FROM outbox WHERE relayed_at IS NOT NULL") != 2 || doc.Queues["events-rules"].SyncID != 2 || scalar[int](t, e.admin, "SELECT attempts FROM outbox WHERE sync_id = 3") != 1 {
		t.Fatalf("only the acknowledged prefix may move: %+v", doc)
	}
	if scalar[int](t, e.admin, "SELECT attempts FROM outbox WHERE sync_id = 4") != 0 || len(f.delivered()) != 3 {
		t.Fatal("the row behind the failed one is not marked and not failed, although its send was accepted")
	}
	f.reject = nil
	e.clearBackoff(t)
	if n, err := r.Sweep(context.Background(), 0); err != nil || n != 2 {
		t.Fatalf("retry relayed %d, err %v", n, err)
	}
	c := &qprobe{probe{name: "c"}, "events-rules"}
	feed(t, ackDispatcher(t, e, func(context.Context, events.CatchUpSignal) { t.Error("distinct groups promise no order between them") }, nil, c), f.delivered())
	for _, id := range ids {
		if c.seen[id.String()] != 1 {
			t.Fatalf("event %s handled %d times", id, c.seen[id.String()])
		}
	}
}
