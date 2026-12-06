package queue

import (
	"context"
	"errors"
	"fmt"
	"sort"

	"github.com/manish96170/draqen-api/internal/platform/clock"
)

// ErrNotFIFO: the ordered event relay sends to FIFO queues only (a standard queue has no group order and no dedupe window).
var ErrNotFIFO = errors.New("queue: the ordered relay needs a FIFO queue URL (.fifo) for every queue")

// SQSFIFO is the transport of the ordered event relay: the same sender as NewSQS (one entry per group in a batch, stop at the first rejected
// entry or unknown outcome of a queue) restricted to FIFO queues, plus a per message acknowledgment. It enforces no position fence: the
// fence is a Postgres row held by the relay (events.ModeFencedPG), because an SQS send cannot be made atomic with it.
type SQSFIFO struct{ *SQS }

var _ Queue = (*SQSFIFO)(nil)

// NewSQSFIFO refuses a URL that is not a FIFO queue.
func NewSQSFIFO(client SQSAPI, urls map[string]string, clk clock.Clock) (*SQSFIFO, error) {
	for name, u := range urls {
		if !isFIFO(u) {
			return nil, fmt.Errorf("%w: %q", ErrNotFIFO, name)
		}
	}
	return &SQSFIFO{NewSQS(client, urls, clk).(*SQS)}, nil
}

// UnsentIndexes lists the messages of the Publish call that are not known to be accepted (the field Unsent).
func (e *PublishError) UnsentIndexes() []int { return e.Unsent }

// PublishAcked sends msgs and reports per message whether SQS accepted it. A message that is not acked may still have been accepted (a batch
// whose outcome is unknown): the caller resends it with the same message, and the FIFO dedupe id (DedupeID) makes that one delivery inside the
// five-minute window. Any error that is not a *PublishError acks nothing.
func (f *SQSFIFO) PublishAcked(ctx context.Context, msgs ...Message) ([]bool, error) {
	acked := make([]bool, len(msgs))
	err := f.Publish(ctx, msgs...)
	var pe *PublishError
	switch {
	case err == nil:
		for i := range acked {
			acked[i] = true
		}
	case errors.As(err, &pe):
		un := append([]int(nil), pe.Unsent...)
		sort.Ints(un)
		for i := range acked {
			acked[i] = true
		}
		for _, i := range un {
			if i >= 0 && i < len(acked) {
				acked[i] = false
			}
		}
	}
	return acked, err
}

// DedupeID is the FIFO deduplication id of m: the workspace id and the dedupe key (outbox id and queue), hashed when it exceeds SQS's limits.
// It is a pure function of the message, so a resend carries the same id.
func DedupeID(m Message) string { return scopedID(m.WorkspaceID, m.DedupeKey) }
