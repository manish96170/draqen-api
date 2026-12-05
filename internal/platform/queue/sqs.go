package queue

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/manish96170/draqen-api/internal/platform/clock"
)

// MaxSQSDelay is the longest per-message delay of SQS; longer delays are run_at in jobs and the tick promotes them.
const MaxSQSDelay = 15 * time.Minute

const sqsBatch = 10

// ErrUnsupported is returned by Subscribe on the SQS queue: in Lambda the event source mapping drives adapters.SQSHandler.
var ErrUnsupported = errors.New("queue: Subscribe is not supported on the SQS queue (the event source mapping drives adapters.SQSHandler)")

// SQS publishes with SendMessageBatch through the provider-neutral SQSAPI port.
type SQS struct {
	client SQSAPI
	urls   map[string]string
	clk    clock.Clock
}

var _ Queue = (*SQS)(nil)

// NewSQS publishes with SendMessageBatch (10); urls maps queue name to URL. The map is copied.
func NewSQS(client SQSAPI, urls map[string]string, clk clock.Clock) Queue {
	cp := make(map[string]string, len(urls))
	for k, v := range urls {
		cp[k] = v
	}
	return &SQS{client: client, urls: cp, clk: clk}
}

func (s *SQS) Subscribe(context.Context, string, Handler, SubOpts) error { return ErrUnsupported }

// Publish validates every message first (nothing is sent when one is invalid), then sends per queue in batches of ten. A rejected
// entry is reported after the remaining batches were sent: the relay republishes, and the dedupe id absorbs the accepted ones.
func (s *SQS) Publish(ctx context.Context, msgs ...Message) error {
	if s.client == nil {
		return fmt.Errorf("%w: no SQS client", ErrBadMessage)
	}
	var order []string
	by := map[string][]BatchEntry{}
	for _, m := range msgs {
		e, err := s.entry(m)
		if err != nil {
			return err
		}
		if _, seen := by[m.Queue]; !seen {
			order = append(order, m.Queue)
		}
		e.ID = strconv.Itoa(len(by[m.Queue]))
		by[m.Queue] = append(by[m.Queue], e)
	}
	var errs []error
	for _, q := range order {
		errs = append(errs, s.send(ctx, q, by[q]))
	}
	return errors.Join(errs...)
}

func (s *SQS) send(ctx context.Context, queue string, entries []BatchEntry) error {
	var errs []error
	for len(entries) > 0 && ctx.Err() == nil {
		n := min(sqsBatch, len(entries))
		res, err := s.client.SendBatch(ctx, s.urls[queue], entries[:n])
		if err != nil {
			errs = append(errs, fmt.Errorf("queue: send to %q: %w", queue, err))
		}
		for _, f := range res.Failed {
			errs = append(errs, failure(queue, f))
		}
		entries = entries[n:]
	}
	if err := ctx.Err(); err != nil {
		errs = append(errs, err)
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
