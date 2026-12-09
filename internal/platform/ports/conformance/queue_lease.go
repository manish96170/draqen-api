package conformance

import (
	"context"

	"github.com/manish96170/draqen-api/internal/platform/queue"
)

// holdHandler never settles a delivery on its own: it blocks until the subscription stops, so only the case acks or lets it expire.
func holdHandler(ctx context.Context, _ queue.Delivery) error {
	<-ctx.Done()
	return nil
}

func queueLeaseCases() []Case[QueueSubject] {
	return []Case[QueueSubject]{
		qCase("an unacknowledged delivery returns after its visibility timeout", func(x qx) {
			ch := x.collectCtx(2, holdHandler)
			x.pub(x.msg(`{}`))
			first := x.recv(ch)
			noErr(x.t, x.s.Expire(context.Background(), 2*x.s.Lease), "expire")
			second := x.recv(ch)
			if second.Attempt != 2 {
				x.t.Errorf("attempt %d, want 2", second.Attempt)
			}
			if err := first.Ack(); err == nil {
				x.t.Errorf("a stale ack was accepted")
			}
			noErr(x.t, second.Ack(), "ack of the current delivery")
			x.quiet(ch)
		}, QueueCapVisibility),
		qCase("extend keeps a delivery past the original timeout", func(x qx) {
			ch := x.collectCtx(2, holdHandler)
			x.pub(x.msg(`{}`))
			d := x.recv(ch)
			noErr(x.t, d.Extend(10*x.s.Lease), "extend")
			noErr(x.t, x.s.Expire(context.Background(), 2*x.s.Lease), "expire")
			x.quiet(ch)
			noErr(x.t, d.Ack(), "ack after extend")
		}, QueueCapVisibility),
	}
}
