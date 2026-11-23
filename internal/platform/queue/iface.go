package queue

import (
	"context"
	"encoding/json"
	"time"

	"github.com/google/uuid"
)

// Trace carries request correlation across the queue.
type Trace struct {
	RequestID   string
	ChainID     uuid.UUID
	ChainDepth  int
	Traceparent string
	RequestedBy uuid.UUID
}

type Message struct {
	Queue       string // catalog queue names (events.md 5.1/5.2)
	Kind        string // "event.dispatch" or a job kind from job_kinds
	WorkspaceID uuid.UUID
	Payload     json.RawMessage // <= 64 KB; bigger -> S3 pointer {v:1, ref:"s3://..."}
	GroupKey    string          // ordering key
	DedupeKey   string          // unique per (queue, workspace) while queued/running
	Delay       time.Duration   // <= 15 min on SQS; longer delays are run_at in jobs
	Meta        Trace
}

type Delivery struct {
	Message
	ID         string
	Attempt    int
	ReceivedAt time.Time
	Ack        func() error // an adapter failure (expired receipt, network) is returned, never swallowed
	Nack       func(delay time.Duration) error
	Extend     func(d time.Duration) error
}

// Handler: nil = ack; error = nack with backoff; Permanent(err) = ack + DLQ record.
type Handler func(ctx context.Context, d Delivery) error

// SubOpts configures Subscribe (additive).
type SubOpts struct{ Concurrency int }

// PGOpts configures the Postgres adapter (additive): 200 ms idle back-off, reaper, group serialisation by advisory lock.
type PGOpts struct{ IdleBackoff time.Duration }

// BatchEntry is one message of a provider-neutral batch send (no AWS types). ID is unique within the batch.
// GroupID is the FIFO ordering key (Message.GroupKey), DedupeID the deduplication id, Delay <= 15 min.
type BatchEntry struct {
	ID       string
	Body     string
	GroupID  string
	DedupeID string
	Delay    time.Duration
}

// BatchFailure reports one rejected entry; Retryable is false for permanent rejections (oversize, invalid id).
type BatchFailure struct {
	ID        string
	Code      string
	Message   string
	Retryable bool
}

// BatchResult lists the entries that failed; the others were accepted. A non-nil error from SendBatch means no entry result is known.
type BatchResult struct{ Failed []BatchFailure }

// SQSAPI is the batch-send port NewSQS needs (<= 10 entries per call). Core code never imports the AWS SDK: an adapter under
// internal/platform/adapters maps this port to the SDK client and its per-entry results.
type SQSAPI interface {
	SendBatch(ctx context.Context, queueURL string, entries []BatchEntry) (BatchResult, error)
}

type Queue interface {
	Publish(ctx context.Context, msgs ...Message) error
	// Subscribe blocks; container/worker mode. In Lambda the event source mapping drives adapters.SQSHandler.
	Subscribe(ctx context.Context, queue string, h Handler, opts SubOpts) error
}
