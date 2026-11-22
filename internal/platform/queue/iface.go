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
	Ack        func()
	Nack       func(delay time.Duration)
	Extend     func(d time.Duration)
}

// Handler: nil = ack; error = nack with backoff; Permanent(err) = ack + DLQ record.
type Handler func(ctx context.Context, d Delivery) error

// SubOpts configures Subscribe (additive).
type SubOpts struct{ Concurrency int }

// PGOpts configures the Postgres adapter (additive): 200 ms idle back-off, reaper, group serialisation by advisory lock.
type PGOpts struct{ IdleBackoff time.Duration }

// SQSAPI is the subset of the SQS client the adapter needs (placeholder shape, additive).
type SQSAPI interface {
	SendMessageBatch(ctx context.Context, queueURL string, bodies []string) error
}

type Queue interface {
	Publish(ctx context.Context, msgs ...Message) error
	// Subscribe blocks; container/worker mode. In Lambda the event source mapping drives adapters.SQSHandler.
	Subscribe(ctx context.Context, queue string, h Handler, opts SubOpts) error
}
