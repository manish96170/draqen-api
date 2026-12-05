package queue

import (
	"context"
	"errors"
	"fmt"
	"strconv"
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
	queue string
	group string
	e     BatchEntry
}

// Publish validates every message first (nothing is sent when one is invalid), then sends per queue. A standard queue sends batches of
// ten and reports every rejection after the last batch. A FIFO queue sends batches in order with at most one entry per group in a
// batch, and stops at the first rejected entry or unknown outcome: a later batch could otherwise overtake it, so the caller republishes
// the whole call (the scoped dedupe ids absorb the accepted ones). Not allowed inside a database transaction.
func (s *SQS) Publish(ctx context.Context, msgs ...Message) error {
	if _, in := db.TxInfoFrom(ctx); in {
		return ErrInTransaction
	}
	if s.client == nil {
		return fmt.Errorf("%w: no SQS client", ErrBadMessage)
	}
	var order []string
	by := map[string][]item{}
	for _, m := range msgs {
		e, err := s.entry(m)
		if err != nil {
			return err
		}
		if _, seen := by[m.Queue]; !seen {
			order = append(order, m.Queue)
		}
		by[m.Queue] = append(by[m.Queue], item{m.Queue, m.GroupKey, e})
	}
	var errs []error
	for _, q := range order {
		errs = append(errs, s.send(ctx, q, by[q]))
	}
	return errors.Join(errs...)
}

// plan splits items into batches of at most ten; on a FIFO queue a group appears at most once per batch and its entries land in
// increasing batch order.
func plan(items []item, fifo bool) [][]BatchEntry {
	var out [][]BatchEntry
	last := map[string]int{}
	for _, it := range items {
		i := 0
		if fifo {
			if l, ok := last[it.group]; ok {
				i = l + 1
			}
		} else if n := len(out); n > 0 {
			i = n - 1
		}
		for i < len(out) && len(out[i]) >= sqsBatch {
			i++
		}
		for i >= len(out) {
			out = append(out, nil)
		}
		it.e.ID = strconv.Itoa(len(out[i]))
		out[i] = append(out[i], it.e)
		last[it.group] = i
	}
	return out
}

func (s *SQS) send(ctx context.Context, queue string, items []item) error {
	fifo := isFIFO(s.urls[queue])
	var errs []error
	for _, batch := range plan(items, fifo) {
		if err := ctx.Err(); err != nil {
			return errors.Join(append(errs, err)...)
		}
		res, err := s.client.SendBatch(ctx, s.urls[queue], batch)
		if err != nil {
			errs = append(errs, fmt.Errorf("queue: send to %q: %w", queue, err))
		}
		for _, f := range res.Failed {
			errs = append(errs, failure(queue, f))
		}
		if fifo && (err != nil || len(res.Failed) > 0) {
			break
		}
	}
	return errors.Join(errs...)
}

func failure(queue string, f BatchFailure) error {
	err := fmt.Errorf("queue: entry %s of %q rejected (%s)", f.ID, queue, f.Code)
	if !f.Retryable {
		return fmt.Errorf("%w: %w", ErrBadMessage, err)
	}
	return err
}
