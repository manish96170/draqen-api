package billing_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/billing"
	"github.com/manish96170/draqen-api/internal/platform/events"
)

var bg = context.Background()

func uid(n byte) uuid.UUID { return uuid.UUID{15: n, 6: 0x70, 8: 0x80} }

func env(typ string, id, user uuid.UUID, at time.Time) events.Envelope {
	p, _ := json.Marshal(map[string]any{"user_id": user, "member_type": "internal"})
	return events.Envelope{ID: id, Type: typ, WorkspaceID: ws, OccurredAt: at, Payload: p}
}

func TestConsumerIdempotentReplay(t *testing.T) {
	r := newRig(t)
	c := billing.NewSeatConsumer(r.svc)
	r.counts.Internal = 6
	e := env("member.unsuspended", uid(1), uid(9), r.clk.Now())
	for range 3 {
		if err := c.Handle(bg, e); err != nil {
			t.Fatal(err)
		}
	}
	if len(r.rows) != 1 || len(r.emitted) != 1 || len(r.enqueued) != 1 {
		t.Fatalf("replay changed state: rows=%d emitted=%d jobs=%d", len(r.rows), len(r.emitted), len(r.enqueued))
	}
	if r.rows[0].Delta != 600 || r.rows[0].After != 600 || r.rows[0].Kind != billing.KindSeatReactivated {
		t.Fatalf("row %+v", r.rows[0])
	}
}

func TestConsumerReorderedEventsRecomputeFromLiveCount(t *testing.T) {
	r := newRig(t)
	c := billing.NewSeatConsumer(r.svc)
	r.counts.Internal = 5
	_ = c.Handle(bg, env("member.unsuspended", uid(1), uid(9), r.clk.Now()))
	r.counts.Internal = 4
	_ = c.Handle(bg, env("member.removed", uid(2), uid(8), r.clk.Now()))
	_ = c.Handle(bg, env("member.unsuspended", uid(1), uid(9), r.clk.Now()))
	if got := r.rows[len(r.rows)-1].After; len(r.rows) != 2 || got != 400 {
		t.Fatalf("rows=%d after=%d", len(r.rows), got)
	}
	if r.rows[1].Kind != billing.KindSeatRemoved || r.rows[1].Delta != -100 {
		t.Fatalf("%+v", r.rows[1])
	}
}

func TestConsumerSameEventDifferentUserIsSeparate(t *testing.T) {
	r := newRig(t)
	r.counts.Internal = 1
	c := billing.NewSeatConsumer(r.svc)
	_ = c.Handle(bg, env("member.unsuspended", uid(1), uid(5), r.clk.Now()))
	r.counts.Internal = 2
	_ = c.Handle(bg, env("member.unsuspended", uid(2), uid(5), r.clk.Now()))
	if len(r.rows) != 2 {
		t.Fatalf("two distinct event ids are two rows, got %d", len(r.rows))
	}
}

func TestConsumerIgnoresOthersAndRejectsBadPayload(t *testing.T) {
	r := newRig(t)
	c := billing.NewSeatConsumer(r.svc)
	if err := c.Handle(bg, env("seat.changed", uid(1), uid(2), r.clk.Now())); err != nil || len(r.rows) != 0 {
		t.Fatalf("own event must be ignored: %v", err)
	}
	bad := events.Envelope{ID: uid(1), Type: "member.unsuspended", WorkspaceID: ws, Payload: []byte("{")}
	if err := c.Handle(bg, bad); !errors.Is(err, events.ErrPermanent) || !errors.Is(err, billing.ErrSeatPayload) {
		t.Fatalf("got %v", err)
	}
	noUser := env("member.unsuspended", uid(1), uuid.Nil, r.clk.Now())
	if err := c.Handle(bg, noUser); !errors.Is(err, events.ErrPermanent) {
		t.Fatalf("got %v", err)
	}
	if c.Name() == "" || c.Queue() != "events-config" {
		t.Fatal("consumer identity")
	}
}

func TestConsumerNestedMemberPayload(t *testing.T) {
	r := newRig(t)
	r.counts.Guest = 1
	p, _ := json.Marshal(map[string]any{"member": map[string]any{"user_id": uid(4), "member_type": "guest"}})
	e := events.Envelope{ID: uid(1), Type: "member.unsuspended", WorkspaceID: ws, Payload: p}
	if err := billing.NewSeatConsumer(r.svc).Handle(bg, e); err != nil || r.rows[0].MemberType != "guest" {
		t.Fatalf("%v %+v", err, r.rows)
	}
}

func TestSuspendUnsuspendSameDayKeepsPeakButNetsZeroOnEOD(t *testing.T) {
	r := newRig(t)
	c := billing.NewSeatConsumer(r.svc)
	r.counts.Internal = 5
	_ = c.Handle(bg, env("member.unsuspended", uid(1), uid(3), r.clk.Now()))
	r.counts.Internal = 4
	_ = c.Handle(bg, env("member.suspended", uid(2), uid(3), r.clk.Now()))
	r.counts.Internal = 5
	_ = c.Handle(bg, env("member.unsuspended", uid(3), uid(3), r.clk.Now()))
	if err := r.svc.SnapshotDay(bg, ws, r.clk.Now(), false); err != nil {
		t.Fatal(err)
	}
	s := r.snaps[billing.UTCDay(r.clk.Now())]
	if s.Billable != 500 || s.Peak != 500 {
		t.Fatalf("%+v", s)
	}
}
