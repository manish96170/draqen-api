package adapters

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"sync/atomic"
	"time"

	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/queue"
)

type outcome struct {
	ok    bool  // finished: acked
	cause error // why it goes back to the queue
}

// delivery builds the Delivery of a record. ID is the SQS message id (stable across redeliveries of one message): it is NOT a jobs row
// id. A job message is a pointer in the payload, which queue.PointerHandler resolves to the job (F00-U120); jobs.Runner.Handle never sees this
// Delivery. The error is the decode error of a malformed body.
func (o SQSOptions) delivery(ctx context.Context, rec SQSMessage) (queue.Delivery, error) {
	m, err := queue.DecodeSQSBody(o.Queue, rec.Body)
	attempt, _ := strconv.Atoi(rec.Attributes["ApproximateReceiveCount"])
	d := queue.Delivery{Message: m, ID: rec.MessageID, Attempt: max(attempt, 1), ReceivedAt: clock.From(ctx).Now().UTC()}
	d.Ack = func() error { return nil }
	d.Extend = func(time.Duration) error { return errNoExtend }
	return d, err
}

func (o SQSOptions) run(ctx context.Context, h queue.Handler, d queue.Delivery, derr error) outcome {
	margin := o.Margin
	if margin <= 0 {
		margin = SafetyMargin
	}
	rctx, cancel, expired := WithMargin(ctx, margin, d.ReceivedAt)
	defer cancel()
	if expired {
		return outcome{cause: errNoTime}
	}
	var nacked atomic.Bool
	d.Nack = func(delay time.Duration) error {
		nacked.Store(true)
		if delay > 0 {
			return errNoDelay
		}
		return nil
	}
	err := derr
	if err == nil {
		err = call(rctx, h, d)
	}
	if err == nil && !nacked.Load() {
		return outcome{ok: true}
	}
	if err == nil {
		err = errors.New("adapters: handler nacked")
	}
	// A permanent failure or a malformed body is not acked either: the message goes back to the queue and follows the redrive policy, so the
	// DLQ keeps it; it is recorded at its last receive (lastReceive), at-least-once: SQS duplicates can give several rows, and a lost final delivery or a recorder failure can leave none.
	return outcome{cause: err}
}

// lastReceive records a record that goes back to the queue at its last receive (SQS redrives it to the DLQ afterwards). The returned
// error is the recorder's.
func (o SQSOptions) lastReceive(ctx context.Context, d queue.Delivery, oc outcome) error {
	if o.MaxReceive <= 0 || d.Attempt < o.MaxReceive || o.OnDead == nil {
		return nil
	}
	err := o.OnDead(ctx, d, oc.cause)
	if errors.Is(err, ErrDeadUnrecorded) {
		return nil // stays a batch item failure: SQS redrives it unrecorded, the batch is not retried for it
	}
	if err != nil {
		return fmt.Errorf("adapters: DLQ record of %s failed at the last receive: %w", d.ID, err)
	}
	return nil
}

func call(ctx context.Context, h queue.Handler, d queue.Delivery) (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("%w (%T)", errPanicked, r)
		}
	}()
	return h(ctx, d)
}
