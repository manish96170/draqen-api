package queue

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/db"
)

// MaxSQSDelay is the longest per-message delay of SQS; longer delays are run_at in jobs and the tick promotes them.
const MaxSQSDelay = 15 * time.Minute

const sqsBatch = 10

var (
	// ErrUnsupported is returned by Subscribe on the SQS queue: in Lambda the event source mapping drives adapters.SQSHandler.
	ErrUnsupported = errors.New("queue: not supported on the SQS queue (the event source mapping drives adapters.SQSHandler)")
	// ErrInTransaction: a network send cannot join, or be rolled back with, a database transaction, so it is refused inside one (the
	// Postgres adapter inserts into the transaction instead). Publish after commit, outside the callback.
	ErrInTransaction = errors.New("queue: SQS publish inside a database transaction is refused")
)

// SQS publishes with SendMessageBatch through the provider-neutral SQSAPI port.
type SQS struct {
	client SQSAPI
	urls   map[string]string
	clk    clock.Clock
}

var _ Queue = (*SQS)(nil)

// NewSQS publishes with SendMessageBatch (10). It is a plain queue.Queue and NOT usable by the ordered event relay: it has no position
// fence (no PublishFenced, OPEN: needs an owner-approved contract), so eventqueue.NewFencedPublisher cannot take it. urls maps queue name to URL (a URL ending in .fifo is a FIFO queue). The map is copied.
func NewSQS(client SQSAPI, urls map[string]string, clk clock.Clock) Queue {
	cp := make(map[string]string, len(urls))
	for k, v := range urls {
		cp[k] = v
	}
	return &SQS{client: client, urls: cp, clk: clk}
}

func (s *SQS) Subscribe(context.Context, string, Handler, SubOpts) error { return ErrUnsupported }

type item struct {
	idx   int // position in the Publish call
	queue string
	group string
	e     BatchEntry
}

// PublishError is returned when a send did not complete. Unsent lists the indexes (into the msgs of the Publish call) that are not
// known to be accepted: rejected entries, entries never attempted and entries of a batch whose outcome is unknown. Retry exactly
// those; do not resend the accepted ones.
//
// Guarantee, narrowly: an entry of a batch with an UNKNOWN outcome (transport error) may already be accepted, so retrying it can
// deliver twice. A FIFO queue deduplicates only within a 5-minute window, a standard queue never, so delivery is at least once and
// handlers must be idempotent.
type PublishError struct {
	Unsent []int
	Err    error
}

func (e *PublishError) Error() string {
	return fmt.Sprintf("queue: %d message(s) not known to be accepted: %v", len(e.Unsent), e.Err)
}

func (e *PublishError) Unwrap() error { return e.Err }

// Publish validates every message first (nothing is sent when one is invalid), then sends per queue. A standard queue sends batches of
// ten and carries on after a failure. A FIFO queue sends batches in order with at most one entry per group in a batch, and stops at
// the first rejected entry or unknown outcome, because a later batch could otherwise overtake it. Any incomplete send returns a
// *PublishError (see there for the retry contract). Not allowed inside a database transaction.
func (s *SQS) Publish(ctx context.Context, msgs ...Message) error {
	if _, in := db.TxInfoFrom(ctx); in {
		return ErrInTransaction
	}
	if s.client == nil {
		return fmt.Errorf("%w: no SQS client", ErrBadMessage)
	}
	var order []string
	by := map[string][]item{}
	for i, m := range msgs {
		e, err := s.entry(m)
		if err != nil {
			return err
		}
		if _, seen := by[m.Queue]; !seen {
			order = append(order, m.Queue)
		}
		by[m.Queue] = append(by[m.Queue], item{i, m.Queue, m.GroupKey, e})
	}
	var errs []error
	unsent := map[int]bool{}
	for _, q := range order {
		errs = append(errs, s.send(ctx, q, by[q], unsent))
	}
	if err := errors.Join(errs...); err != nil {
		out := make([]int, 0, len(unsent))
		for i := range msgs {
			if unsent[i] {
				out = append(out, i)
			}
		}
		return &PublishError{Unsent: out, Err: err}
	}
	return nil
}
