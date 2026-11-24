package eventqueue

import (
	"context"

	"github.com/manish96170/draqen-api/internal/platform/events"
	"github.com/manish96170/draqen-api/internal/platform/queue"
)

type publisher struct{ q queue.Queue }

// NewPublisher adapts a queue to events.Publisher. With the Postgres adapter, Publish inside the relay's transaction joins it, so publish
// and mark are atomic (F00 8.9); with a network adapter the mark follows the send (at-least-once).
func NewPublisher(q queue.Queue) events.Publisher { return publisher{q} }

func (p publisher) Publish(ctx context.Context, msgs ...events.Dispatch) error {
	out := make([]queue.Message, len(msgs))
	for i, m := range msgs {
		out[i] = queue.Message{Queue: m.Queue, Kind: events.DispatchKind, WorkspaceID: m.Workspace, Payload: m.Payload, GroupKey: m.GroupKey, DedupeKey: m.DedupeKey}
	}
	return p.q.Publish(ctx, out...)
}

// Handler is the queue handler of one event queue (queue.Subscribe in a container, adapters.SQSHandler in Lambda). A permanent failure is
// acked as dead; anything else is retried with the queue's back-off.
func Handler(d *events.Dispatcher, queueName string) queue.Handler {
	return func(ctx context.Context, dv queue.Delivery) error {
		err := d.Deliver(ctx, queueName, dv.WorkspaceID, dv.Kind, dv.Payload)
		if err != nil && events.IsPermanent(err) {
			return queue.Permanent(err)
		}
		return err
	}
}
