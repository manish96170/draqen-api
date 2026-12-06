package eventqueue

import (
	"context"

	"github.com/manish96170/draqen-api/internal/platform/events"
	"github.com/manish96170/draqen-api/internal/platform/queue"
)

// AckedQueue is a network queue that reports an acknowledgment per message: *queue.SQSFIFO.
type AckedQueue interface {
	queue.Queue
	PublishAcked(ctx context.Context, msgs ...queue.Message) ([]bool, error)
}

type ackedPublisher struct{ q AckedQueue }

// NewAckedPublisher adapts the FIFO transport of the ordered relay (events.ModeFencedPG): the relay keeps the position fence in Postgres and marks
// only acknowledged rows; the dedupe id of a message is stable, so a resend after an unknown outcome is one delivery inside the FIFO window. Use it
// for SQS FIFO; the Postgres queue takes NewTxPublisher.
func NewAckedPublisher(q AckedQueue) events.AckPublisher { return ackedPublisher{q} }

func (ackedPublisher) DeliveryMode() string { return events.ModeFencedPG }

func (p ackedPublisher) Publish(context.Context, ...events.Dispatch) error {
	return events.ErrUnsafePublisher // the acked relay never calls it; a caller that does gets no acknowledgment to rely on
}

func (p ackedPublisher) PublishAcked(ctx context.Context, msgs ...events.Dispatch) ([]bool, error) {
	ms := toMessages(msgs)
	for i := range ms {
		if ms[i].GroupKey == "" {
			ms[i].GroupKey = ms[i].Queue // FIFO needs a group; one per (workspace, queue) keeps the order the fence covers
		}
	}
	return p.q.PublishAcked(ctx, ms...)
}
