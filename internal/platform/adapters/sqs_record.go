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
	ok        bool  // finished: acked, or dead-lettered and recorded
	cause     error // why it goes back to the queue
	attempted bool  // OnDead already ran for this record
	recErr    error // its error
}

// delivery builds the Delivery of a record. ID is the SQS message id (stable across redeliveries of one message): it is NOT a jobs row
// id, because the body carries none (OPEN contract gap, see queue.DecodeSQSBody); jobs.Runner.Handle cannot use this adapter yet.
// The error is the decode error of a malformed body.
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
	if queue.IsPermanent(err) || errors.Is(err, queue.ErrBadMessage) {
		if o.OnDead == nil {
			return outcome{cause: err}
		}
		rerr := o.OnDead(ctx, d, err)
		return outcome{ok: rerr == nil, cause: err, attempted: true, recErr: rerr}
	}
	return outcome{cause: err}
}

// lastReceive records a record that goes back to the queue at its last receive (SQS redrives it to the DLQ afterwards). The returned
// error is the recorder's.
func (o SQSOptions) lastReceive(ctx context.Context, d queue.Delivery, oc outcome) error {
	if o.MaxReceive <= 0 || d.Attempt < o.MaxReceive || o.OnDead == nil {
		return nil
	}
	err := oc.recErr
	if !oc.attempted {
		err = o.OnDead(ctx, d, oc.cause)
	}
	if err != nil {
		return fmt.Errorf("adapters: DLQ record of %s failed at the last receive: %w", d.ID, err)
	}
	return nil
}

func call(ctx context.Context, h queue.Handler, d queue.Delivery) (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("adapters: handler panicked (%T)", r)
		}
	}()
	return h(ctx, d)
}
