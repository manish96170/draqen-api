package adapters

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/manish96170/draqen-api/internal/platform/queue"
)

// SQSMessage, SQSEvent, SQSBatchItemFailure and SQSEventResponse mirror the Lambda SQS event JSON (own types: the binary does not carry
// the Lambda events package).
type SQSMessage struct {
	MessageID      string            `json:"messageId"`
	ReceiptHandle  string            `json:"receiptHandle"`
	Body           string            `json:"body"`
	Attributes     map[string]string `json:"attributes"`
	EventSourceARN string            `json:"eventSourceARN"`
}

type SQSEvent struct {
	Records []SQSMessage `json:"Records"`
}

type SQSBatchItemFailure struct {
	ItemIdentifier string `json:"itemIdentifier"`
}

// SQSEventResponse is the partial-batch response: only the listed messages return to the queue (the function needs
// ReportBatchItemFailures on its event source mapping). The JSON always carries the array.
type SQSEventResponse struct {
	BatchItemFailures []SQSBatchItemFailure `json:"batchItemFailures"`
}

// SQSOptions configures SQSHandler. Queue is the logical queue name. Group-failure skipping applies only to a FIFO queue, which is
// read from the record's eventSourceARN (suffix .fifo); FIFO is the fallback when a record carries no ARN. A MessageGroupId alone
// proves nothing: standard fair queues carry one too. MaxReceive is the redrive maxReceiveCount of the queue and OnDead the DLQ recorder: both are
// required (SQSHandler returns ErrSQSConfig otherwise).
//
// OnDead records system.dlq_message_received for a message that will not be handled again; it must be idempotent per Delivery.ID.
// It runs (a) for a Permanent or malformed message, which is acked only when the record succeeded, and (b) on the last receive
// (Attempt >= MaxReceive) for EVERY record that goes back to the queue: handler error, panic, nack, a record skipped behind a failed
// FIFO group, or one skipped for lack of time. A failing recorder at the last receive is returned as the invocation error (the
// batch is retried), never swallowed; SQS may still redrive a message whose last chance to be recorded failed, so the DLQ consumer
// must also tolerate a message without a record.
type SQSOptions struct {
	Queue      string
	FIFO       bool
	MaxReceive int
	Margin     time.Duration // default SafetyMargin
	OnDead     func(ctx context.Context, d queue.Delivery, cause error) error
}

// ErrSQSConfig: SQSHandler needs a handler, a queue name, MaxReceive > 0 and OnDead, so a last receive can always be recorded.
var ErrSQSConfig = errors.New("adapters: SQSHandler needs Handler, Queue, MaxReceive > 0 and OnDead")

var (
	errNoExtend     = errors.New("adapters: Extend is not available in a Lambda invocation (no visibility change on the port)")
	errNoDelay      = errors.New("adapters: Nack delay is not available (the redelivery time is the queue's visibility timeout)")
	errGroupSkipped = errors.New("adapters: skipped behind a failed message of the same FIFO group")
	errNoTime       = errors.New("adapters: not enough invocation time left")
	errPanicked     = errors.New("adapters: handler panicked")
)

// SQSHandler runs h once per record, in order, and reports the failed records. On a FIFO queue the later records of a failed group are
// reported without running. Each record gets a context that ends Margin before the invocation deadline.
func SQSHandler(h queue.Handler, o SQSOptions) (func(context.Context, SQSEvent) (SQSEventResponse, error), error) {
	if h == nil || o.Queue == "" || o.MaxReceive <= 0 || o.OnDead == nil {
		return nil, ErrSQSConfig
	}
	return func(ctx context.Context, ev SQSEvent) (SQSEventResponse, error) {
		resp := SQSEventResponse{BatchItemFailures: []SQSBatchItemFailure{}}
		failedGroups := map[string]bool{}
		var errs []error
		for _, rec := range ev.Records {
			g := rec.Attributes["MessageGroupId"]
			fifo := g != "" && o.isFIFO(rec) // the logical group_key of the body never causes skipping
			d, derr := o.delivery(ctx, rec)
			var oc outcome
			if fifo && failedGroups[g] {
				oc = outcome{cause: errGroupSkipped}
			} else {
				oc = o.run(ctx, h, d, derr)
			}
			if oc.ok {
				continue
			}
			resp.BatchItemFailures = append(resp.BatchItemFailures, SQSBatchItemFailure{rec.MessageID})
			if fifo {
				failedGroups[g] = true
			}
			if err := o.lastReceive(ctx, d, oc); err != nil {
				errs = append(errs, err)
			}
		}
		return resp, errors.Join(errs...)
	}, nil
}

func (o SQSOptions) isFIFO(rec SQSMessage) bool {
	if rec.EventSourceARN == "" {
		return o.FIFO
	}
	return strings.HasSuffix(rec.EventSourceARN, ".fifo")
}
