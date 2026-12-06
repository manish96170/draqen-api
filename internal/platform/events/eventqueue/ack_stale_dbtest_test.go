//go:build dbtest

package eventqueue_test

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/events"
)

// A stale holder fails closed. Its lease ran out and a relay of another mode relayed the rows: the late settle finds them marked and is fenced with
// ErrFenced (no mark-count error, no change); and while another mode holds the scope's lock, a settle is fenced too.
func TestStaleSettleFailsClosedWhenRowsAreMarkedOrTheScopeIsHeld(t *testing.T) {
	for _, name := range []string{"rows already marked", "scope held by another mode"} {
		t.Run(name, func(t *testing.T) {
			e := startPG(t)
			ws := uuid.New()
			seed(t, e.admin, ws, 1, 3, "events-index")
			f, m := newFifo(), &metrics{}
			release := make(chan struct{})
			f.hold, f.inCall = release, make(chan struct{})
			aErr := make(chan error, 1)
			go func() { _, err := ackRelay(t, e.open(t), f, m).Sweep(context.Background(), 0); aErr <- err }()
			<-f.inCall
			if _, err := e.admin.Exec(context.Background(), "UPDATE outbox_relay_state SET lease_until = now() - interval '1 second' WHERE relay_name = 'fence:' || $1::text", ws); err != nil {
				t.Fatal(err)
			}
			ctx := context.Background()
			if name == "rows already marked" {
				pub := &recPub{}
				if n, err := newRelayDB(t, e.open(t), pub, nil).Sweep(ctx, 0); err != nil || n != 3 {
					t.Fatalf("the other mode must take over an expired lease: %d %v", n, err)
				}
			} else {
				tx, err := e.admin.Begin(ctx)
				if err != nil {
					t.Fatal(err)
				}
				defer func() { _ = tx.Rollback(ctx) }()
				if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(hashtextextended('outbox-relay:' || $1::text, 0))", ws.String()); err != nil {
					t.Fatal(err)
				}
			}
			close(release)
			if err := <-aErr; !errors.Is(err, events.ErrFenced) || m.get("relay_fenced_total") != 1 {
				t.Fatalf("the stale settle must be fenced, not fail with a count error: %v", err)
			}
			want := map[string]int{"rows already marked": 3, "scope held by another mode": 0}[name]
			if scalar[int](t, e.admin, "SELECT count(*) FROM outbox WHERE relayed_at IS NOT NULL") != want {
				t.Fatal("the stale settle changed the rows")
			}
		})
	}
}

// A relay of another mode whose rows a stale settle marks between its load and its mark treats them as relayed and raises no error.
func TestAnotherModeRelayToleratesRowsMarkedByAStaleSettle(t *testing.T) {
	e := startPG(t)
	ws := uuid.New()
	seed(t, e.admin, ws, 1, 3, "events-index")
	pub, once := &recPub{}, false
	pub.fail = func(events.Dispatch) error {
		if !once { // the stale settle commits its marks while this relay is between load and mark
			once = true
			_, err := e.admin.Exec(context.Background(), "UPDATE outbox SET relayed_at = now()")
			return err
		}
		return nil
	}
	if n, err := newRelayDB(t, e.open(t), pub, nil).Sweep(context.Background(), 0); err != nil || n != 3 {
		t.Fatalf("relayed %d, err %v", n, err)
	}
	if scalar[int](t, e.admin, "SELECT count(*) FROM outbox WHERE relayed_at IS NULL") != 0 {
		t.Fatal("rows left unrelayed")
	}
}
