package billing_test

import (
	"slices"
	"testing"

	"github.com/manish96170/draqen-api/internal/billing"
	"github.com/manish96170/draqen-api/internal/gen/eventcat"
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

func TestConsumerIgnoresUncataloguedMemberEvents(t *testing.T) {
	r := newRig(t)
	r.counts.Internal = 3
	c := billing.NewSeatConsumer(r.svc)
	for _, typ := range []string{"member.joined", "member.placeholder_claimed", "member.type_changed"} {
		if err := c.Handle(bg, env(typ, uid(1), uid(2), r.clk.Now())); err != nil || len(r.rows) != 0 {
			t.Fatalf("%s: %v rows=%d", typ, err, len(r.rows))
		}
	}
}
