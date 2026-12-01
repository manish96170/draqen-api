package eventqueue

import (
	"context"
	"errors"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/events"
	"github.com/manish96170/draqen-api/internal/platform/queue"
)

// Fence is the position of one message for a fenced transport: per (Workspace, Queue) it keeps the highest accepted (SyncID, Seq, CreatedMicros)
// and rejects a lower one; an equal position is accepted only for the same DedupeKey. The check and the send are one atomic step of the transport.
type Fence struct {
	Workspace        uuid.UUID
	Queue, DedupeKey string
	SyncID           int64
	Seq              int
	CreatedMicros    int64
}

// FencedQueue is a queue whose transport enforces Fence atomically with the send (for example a conditional write next to an SQS send).
type FencedQueue interface {
	queue.Queue
	PublishFenced(ctx context.Context, fences []Fence, msgs ...queue.Message) error
}

type txPublisher struct{ q queue.Queue }

// NewTxPublisher adapts the Postgres queue: Publish joins the transaction found in ctx, which the relay opens as draqen_app for a workspace and commits
// before the system role marks the rows: at least once, deduplicated by the dedupe key (ModeDeduped, not atomic). Do not pass a network queue.
func NewTxPublisher(q queue.Queue) (events.ModePublisher, error) {
	// the exact dynamic type: a wrapper that embeds *queue.PG has every method of it and may still send on its own
	if pg, ok := q.(*queue.PG); !ok || pg == nil {
		return nil, ErrQueueNotTransactional
	}
	return txPublisher{q}, nil
}

// ErrQueueNotTransactional: the queue is not exactly *queue.PG and may send on its own, before the relay's fence and commit, so ModeDeduped would be a false claim (stale, out-of-order
// publication after a lost lock). Use NewFencedPublisher for a network queue.
var ErrQueueNotTransactional = errors.New("eventqueue: the queue does not join the relay transaction (JoinsContextTx); use a fenced publisher")

func (txPublisher) DeliveryMode() string { return events.ModeDeduped }

func (p txPublisher) Publish(ctx context.Context, msgs ...events.Dispatch) error {
	return p.q.Publish(ctx, toMessages(msgs)...)
}

type fencedPublisher struct{ q FencedQueue }

// NewFencedPublisher adapts a network queue that enforces Fence; the mark follows the send (at-least-once).
func NewFencedPublisher(q FencedQueue) events.ModePublisher { return fencedPublisher{q} }

func (fencedPublisher) DeliveryMode() string { return events.ModeFenced }

func (p fencedPublisher) Publish(ctx context.Context, msgs ...events.Dispatch) error {
	f := make([]Fence, len(msgs))
	for i, m := range msgs {
		f[i] = Fence{m.Workspace, m.Queue, m.DedupeKey, m.SyncID, m.Seq, m.CreatedMicros}
	}
	return p.q.PublishFenced(ctx, f, toMessages(msgs)...)
}

func toMessages(msgs []events.Dispatch) []queue.Message {
	out := make([]queue.Message, len(msgs))
	for i, m := range msgs {
		out[i] = queue.Message{Queue: m.Queue, Kind: events.DispatchKind, WorkspaceID: m.Workspace, Payload: m.Payload, GroupKey: m.GroupKey, DedupeKey: m.DedupeKey}
	}
	return out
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
