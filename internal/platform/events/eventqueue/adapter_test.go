package eventqueue_test

import (
	"context"
	"errors"
	"testing"

	"github.com/manish96170/draqen-api/internal/platform/events/eventqueue"
	"github.com/manish96170/draqen-api/internal/platform/queue"
)

type plainQueue struct{}

func (plainQueue) Publish(context.Context, ...queue.Message) error { return nil }
func (plainQueue) Subscribe(context.Context, string, queue.Handler, queue.SubOpts) error {
	return nil
}

// R2-4: ModeDeduped claims that the jobs are inserted inside the transaction the relay opens (and fences); a queue that sends on its own would publish
// before the fence, so the adapter refuses it.
func TestTxPublisherRefusesAQueueThatDoesNotJoinTheTransaction(t *testing.T) {
	if p, err := eventqueue.NewTxPublisher(plainQueue{}); !errors.Is(err, eventqueue.ErrQueueNotTransactional) || p != nil {
		t.Fatalf("a plain queue was accepted: %v %v", p, err)
	}
	if p, err := eventqueue.NewTxPublisher(nil); err == nil || p != nil {
		t.Fatalf("a nil queue was accepted: %v", err)
	}
}

// R3-3: a wrapper that embeds *queue.PG satisfies every method set the PG has, yet its Publish is its own: only the exact *queue.PG is accepted.
type spoof struct{ *queue.PG }

func (spoof) Publish(context.Context, ...queue.Message) error { return nil }

func TestTxPublisherAcceptsOnlyTheExactPostgresQueue(t *testing.T) {
	if p, err := eventqueue.NewTxPublisher(spoof{&queue.PG{}}); !errors.Is(err, eventqueue.ErrQueueNotTransactional) || p != nil {
		t.Fatalf("an embedding wrapper that overrides Publish was accepted: %v %v", p, err)
	}
	if p, err := eventqueue.NewTxPublisher((*queue.PG)(nil)); err == nil || p != nil {
		t.Fatalf("a nil *queue.PG was accepted: %v", err)
	}
	if p, err := eventqueue.NewTxPublisher(&queue.PG{}); err != nil || p == nil {
		t.Fatalf("the real *queue.PG was refused: %v", err)
	}
}
