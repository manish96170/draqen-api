package billing_test

import (
	"encoding/json"
	"slices"
	"testing"

	"github.com/manish96170/draqen-api/internal/billing"
	"github.com/manish96170/draqen-api/internal/gen/eventcat"
	"github.com/manish96170/draqen-api/internal/platform/events"
)

func TestConsumerHandlesExactlyTheCataloguedTypes(t *testing.T) {
	want := []string{}
	for _, typ := range []string{"member.joined", "member.placeholder_claimed", "member.suspended", "member.unsuspended", "member.removed", "member.type_changed"} {
		if e, ok := eventcat.Lookup(typ); ok && slices.Contains(e.Topics, billing.SeatConsumerQueue) {
			want = append(want, typ)
		}
	}
	slices.Sort(want)
	if got := billing.SeatEventTypes(); !slices.Equal(got, want) {
		t.Fatalf("consumer handles %v, the catalogue delivers %v to %s", got, want, billing.SeatConsumerQueue)
	}
}

func TestConsumerHandlesFiveTypes(t *testing.T) {
	want := []string{"member.joined", "member.placeholder_claimed", "member.removed", "member.suspended", "member.unsuspended"}
	if got := billing.SeatEventTypes(); !slices.Equal(got, want) {
		t.Fatalf("consumer handles %v, want %v", got, want)
	}
}

func TestConsumerIgnoresTypeChanged(t *testing.T) {
	r := newRig(t)
	r.counts.Internal = 3
	c := billing.NewSeatConsumer(r.svc)
	if err := c.Handle(bg, env("member.type_changed", uid(1), uid(2), r.clk.Now())); err != nil || len(r.rows) != 0 {
		t.Fatalf("member.type_changed: %v rows=%d", err, len(r.rows))
	}
}

func TestConsumerJoinedAndClaimedAddASeatOnce(t *testing.T) {
	for _, typ := range []string{"member.joined", "member.placeholder_claimed"} {
		r := newRig(t)
		r.counts.Internal = 4
		c := billing.NewSeatConsumer(r.svc)
		p, _ := json.Marshal(map[string]any{"member": map[string]any{"user_id": uid(2), "member_type": "internal"}, "source": "invitation"})
		e := events.Envelope{ID: uid(1), Type: typ, WorkspaceID: ws, OccurredAt: r.clk.Now(), Payload: p}
		for range 2 {
			if err := c.Handle(bg, e); err != nil {
				t.Fatalf("%s: %v", typ, err)
			}
		}
		if len(r.rows) != 1 || r.rows[0].Kind != billing.KindSeatAdded || r.rows[0].Delta != 400 || r.rows[0].MemberType != "internal" || r.rows[0].UserID != uid(2) {
			t.Fatalf("%s: rows %+v", typ, r.rows)
		}
	}
}
