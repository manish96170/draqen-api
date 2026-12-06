package testkit

import (
	"context"
	"testing"

	"github.com/manish96170/draqen-api/internal/platform/events"
)

func TestAckPublisherAcksDedupesAndStopsAtAReject(t *testing.T) {
	p := &AckPublisher{Reject: map[string]bool{"c": true}}
	d := func(k string) events.Dispatch { return events.Dispatch{DedupeKey: k} }
	acked, err := p.PublishAcked(context.Background(), d("a"), d("b"), d("c"), d("d"))
	if err == nil || len(acked) != 4 || !acked[0] || !acked[1] || acked[2] || acked[3] || len(p.Sent) != 2 {
		t.Fatalf("%v %v", acked, err)
	}
	delete(p.Reject, "c")
	if _, err := p.PublishAcked(context.Background(), d("a"), d("c")); err != nil || len(p.Sent) != 3 {
		t.Fatalf("a resent key is absorbed: %v %d", err, len(p.Sent))
	}
	p.Err = context.DeadlineExceeded
	if acked, err := p.PublishAcked(context.Background(), d("x")); err == nil || acked[0] || len(p.Maybe) != 1 {
		t.Fatalf("unknown outcome acks nothing: %v %v", acked, err)
	}
	if p.Publish(context.Background()) != events.ErrUnsafePublisher || p.DeliveryMode() != events.ModeFencedPG {
		t.Fatal("mode")
	}
}
