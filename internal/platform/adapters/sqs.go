package adapters

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/queue"
)

// SQSMessage, SQSEvent, SQSBatchItemFailure and SQSEventResponse mirror the Lambda SQS event JSON (own types: the binary does not carry
// the Lambda events package).
type SQSMessage struct {
	MessageID     string            `json:"messageId"`
	ReceiptHandle string            `json:"receiptHandle"`
	Body          string            `json:"body"`
	Attributes    map[string]string `json:"attributes"`
}

type SQSEvent struct {
	Records []SQSMessage `json:"Records"`
}

type SQSBatchItemFailure struct {
	ItemIdentifier string `json:"itemIdentifier"`
}

// SQSEventResponse is the partial-batch response: only the listed messages return to the queue (the function needs
// ReportBatchItemFailures on its event source mapping). It is never nil-valued: the JSON always carries the array.
type SQSEventResponse struct {
	BatchItemFailures []SQSBatchItemFailure `json:"batchItemFailures"`
}

// SQSOptions configures SQSHandler. MaxReceive is the redrive maxReceiveCount of the queue (0 = unknown). OnDead records a message that
// will not be retried (a Permanent error, or a failure at the last receive) as system.dlq_message_received; when it fails the message
// stays a batch failure instead of being lost.
type SQSOptions struct {
	Queue      string
	MaxReceive int
	Margin     time.Duration // default SafetyMargin
	OnDead     func(ctx context.Context, d queue.Delivery, cause error) error
}

var errNoExtend = errors.New("adapters: Extend is not available in a Lambda invocation")

// SQSHandler runs h once per record, in order, and reports the failed records. After a failure the later records of the same message
// group are reported without running (FIFO order). Each record gets a context that ends Margin before the invocation deadline.
func SQSHandler(h queue.Handler, o SQSOptions) func(context.Context, SQSEvent) (SQSEventResponse, error) {
	return func(ctx context.Context, ev SQSEvent) (SQSEventResponse, error) {
		resp := SQSEventResponse{BatchItemFailures: []SQSBatchItemFailure{}}
		failedGroups := map[string]bool{}
		for _, rec := range ev.Records {
			g := rec.Attributes["MessageGroupId"]
			if (g != "" && failedGroups[g]) || !o.record(ctx, h, rec) {
				resp.BatchItemFailures = append(resp.BatchItemFailures, SQSBatchItemFailure{rec.MessageID})
				failedGroups[g] = true
			}
		}
		return resp, nil
	}
}

// record reports whether the record is finished (acked or dead-lettered).
func (o SQSOptions) record(ctx context.Context, h queue.Handler, rec SQSMessage) (ok bool) {
	now := clock.From(ctx).Now().UTC()
	margin := o.Margin
	if margin <= 0 {
		margin = SafetyMargin
	}
	rctx, cancel, expired := WithMargin(ctx, margin, now)
	defer cancel()
	if expired {
		return false
	}
	m, err := queue.DecodeSQSBody(o.Queue, rec.Body, rec.Attributes["MessageGroupId"], rec.Attributes["MessageDeduplicationId"])
	attempt, _ := strconv.Atoi(rec.Attributes["ApproximateReceiveCount"])
	d := queue.Delivery{Message: m, ID: rec.MessageID, Attempt: max(attempt, 1), ReceivedAt: now}
	nacked := false
	d.Ack = func() error { return nil }
	d.Nack = func(time.Duration) error { nacked = true; return nil }
	d.Extend = func(time.Duration) error { return errNoExtend }
	if err == nil {
		err = call(rctx, h, d)
	}
	if err == nil && !nacked {
		return true
	}
	if err == nil {
		err = errors.New("adapters: handler nacked")
	}
	if queue.IsPermanent(err) || errors.Is(err, queue.ErrBadMessage) {
		return o.OnDead != nil && o.OnDead(ctx, d, err) == nil
	}
	if o.MaxReceive > 0 && d.Attempt >= o.MaxReceive && o.OnDead != nil {
		_ = o.OnDead(ctx, d, err) // last receive: the redrive moves it to the DLQ; the record is best effort
	}
	return false
}

func call(ctx context.Context, h queue.Handler, d queue.Delivery) (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("adapters: handler panicked (%T)", r)
		}
	}()
	return h(ctx, d)
}
