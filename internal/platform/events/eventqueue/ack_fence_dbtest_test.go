//go:build dbtest

package eventqueue_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/events"
)

// Lease loss and stale send. Relay A claims the fence and its send is held at the transport. A's lease expires, relay B takes the fence (epoch 2),
// sends and acknowledges. When A's old send is finally released it arrives behind B's newer ones: inside the dedupe window the transport absorbs it,
// beyond it the transport delivers a duplicate and the inbox absorbs that. Either way A cannot mark a row or move the fence, and no event is lost.
func TestStaleSendAfterLeaseLossNeverAdvancesTheFence(t *testing.T) {
	for name, wait := range map[string]time.Duration{"inside the window": 0, "beyond the window": 6 * time.Minute} {
		t.Run(name, func(t *testing.T) {
			e := startPG(t)
			ws := uuid.New()
			seed(t, e.admin, ws, 1, 5, "events-index")
			f, ma, mb := newFifo(), &metrics{}, &metrics{}
			release := make(chan struct{})
			f.hold, f.inCall = release, make(chan struct{})
			a, b := ackRelay(t, e.open(t), f, ma), ackRelay(t, e.open(t), f, mb)
			aErr := make(chan error, 1)
			go func() { _, err := a.Sweep(context.Background(), 0); aErr <- err }()
			<-f.inCall
			if _, leader := e.fenceDoc(t, ws); leader == nil {
				t.Fatal("A must hold the fence while its send is in flight")
			}
			if n, err := b.Sweep(context.Background(), 0); err != nil || n != 0 || f.callCount() != 1 {
				t.Fatalf("a live lease keeps B out: relayed %d, err %v, calls %d", n, err, f.callCount())
			}
			if _, err := e.admin.Exec(context.Background(), "UPDATE outbox_relay_state SET lease_until = now() - interval '1 second' WHERE relay_name = 'fence:' || $1::text", ws); err != nil {
				t.Fatal(err)
			}
			if n, err := b.Sweep(context.Background(), 0); err != nil || n != 5 {
				t.Fatalf("B relayed %d, err %v", n, err)
			}
			_, before := e.fence(t, ws)
			f.clk.Advance(wait)
			close(release)
			if err := <-aErr; !errors.Is(err, events.ErrFenced) {
				t.Fatalf("A must be fenced, got %v", err)
			}
			if _, after := e.fence(t, ws); after != before {
				t.Fatalf("the stale relay moved the fence row:\n%s\n%s", before, after)
			}
			doc, leader := e.fenceDoc(t, ws)
			if doc.Epoch != 2 || leader != nil || doc.Queues["events-index"].SyncID != 5 || ma.get("relay_fenced_total") != 1 || mb.get("relay_fenced_total") != 0 {
				t.Fatalf("%+v %v", doc, leader)
			}
			want := map[string]int{"inside the window": 5, "beyond the window": 10}[name]
			if scalar[int](t, e.admin, "SELECT count(*) FROM outbox WHERE relayed_at IS NULL") != 0 || len(f.delivered()) != want {
				t.Fatalf("deliveries %d, want %d", len(f.delivered()), want)
			}
			c, signals := &qprobe{probe{name: "c"}, "events-index"}, 0
			d := ackDispatcher(t, e, func(context.Context, events.CatchUpSignal) { signals++ }, nil, c)
			feed(t, d, f.delivered())
			for _, id := range e.ids(t, ws) {
				if c.seen[id.String()] != 1 {
					t.Fatalf("event %s handled %d times", id, c.seen[id.String()])
				}
			}
			if (signals > 0) != (wait > 0) {
				t.Fatalf("a late duplicate behind newer events is a reorder hint (%d signals), an absorbed one is silent", signals)
			}
		})
	}
}

// A relay that crashed after its claim blocks the scope until its lease ends, then a new relay takes over with a higher epoch and resends.
func TestCrashedHolderBlocksUntilTheLeaseEnds(t *testing.T) {
	e := startPG(t)
	ws := uuid.New()
	seed(t, e.admin, ws, 1, 3, "events-index")
	if _, err := e.admin.Exec(context.Background(), `INSERT INTO outbox_relay_state (relay_name, topics, leader_id, lease_until, last_relayed_ref)
 VALUES ('fence:' || $1::text, '{}', 'dead-relay', now() + interval '1 hour', '{"v":1,"epoch":4}')`, ws); err != nil {
		t.Fatal(err)
	}
	f := newFifo()
	r := ackRelay(t, e.open(t), f, nil)
	if n, err := r.Sweep(context.Background(), 0); err != nil || n != 0 || f.callCount() != 0 {
		t.Fatalf("a live foreign lease means no send: %d %v", n, err)
	}
	if _, err := e.admin.Exec(context.Background(), "UPDATE outbox_relay_state SET lease_until = now() - interval '1 second' WHERE relay_name LIKE 'fence:%'"); err != nil {
		t.Fatal(err)
	}
	if n, err := r.Sweep(context.Background(), 0); err != nil || n != 3 {
		t.Fatalf("%d %v", n, err)
	}
	if doc, leader := e.fenceDoc(t, ws); doc.Epoch != 5 || leader != nil {
		t.Fatalf("%+v %v", doc, leader)
	}
}

// The token is compared as well as the epoch: a row whose epoch still matches but whose holder is somebody else (an operator or another relay wrote it)
// is not ours to settle.
func TestSettleNeedsTheTokenNotOnlyTheEpoch(t *testing.T) {
	e := startPG(t)
	ws := uuid.New()
	seed(t, e.admin, ws, 1, 3, "events-index")
	f, m := newFifo(), &metrics{}
	release := make(chan struct{})
	f.hold, f.inCall = release, make(chan struct{})
	a := ackRelay(t, e.open(t), f, m)
	aErr := make(chan error, 1)
	go func() { _, err := a.Sweep(context.Background(), 0); aErr <- err }()
	<-f.inCall
	if _, err := e.admin.Exec(context.Background(), "UPDATE outbox_relay_state SET leader_id = 'someone-else' WHERE relay_name = 'fence:' || $1::text", ws); err != nil {
		t.Fatal(err)
	}
	close(release)
	if err := <-aErr; !errors.Is(err, events.ErrFenced) || m.get("relay_fenced_total") != 1 {
		t.Fatalf("a holder whose token was replaced must be fenced: %v", err)
	}
	if scalar[int](t, e.admin, "SELECT count(*) FROM outbox WHERE relayed_at IS NOT NULL") != 0 {
		t.Fatal("nothing may be marked by a fenced relay")
	}
}
