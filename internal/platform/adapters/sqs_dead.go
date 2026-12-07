package adapters

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/events"
	"github.com/manish96170/draqen-api/internal/platform/queue"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
	"github.com/manish96170/draqen-api/internal/platform/tenancy"
)

// DeadEventType is the catalogue event of a message that SQS will redrive to its dead-letter queue (events.md 3.23, RULE-22).
const DeadEventType = "system.dlq_message_received"

// ErrDeadUnrecorded: the recorder cannot attribute the message (malformed body, or a workspace that does not exist or is not active), so
// it writes nothing. SQSHandler leaves the message in the queue as a batch item failure and SQS redrives it unrecorded (B46-4 accepts an
// unrecorded redrive, never a deletion); the batch is not retried because of it.
var ErrDeadUnrecorded = errors.New("adapters: message not attributable to a workspace, not recorded")

// DeadRecorder returns the SQSOptions.OnDead of an SQS worker: it stages DeadEventType on a transaction of its own and commits it. The
// workspace comes from the body, which only the producers of the queue (IAM-restricted) can write; the recorder still checks it with ws
// (it must exist and be active) before it opens a tenant transaction, so a forged workspace that does not exist writes nothing. A forged
// but existing workspace cannot be told from a real one: the body carries no job or outbox reference to check (queue.DecodeSQSBody, open
// contract gap), so the queue's producer trust boundary is the residual risk (OPEN owner item). A system message (no workspace) has no
// tenant stream and is not recorded here. Nothing is acked by the recorder: the message is redriven in every case. A message recorded twice
// (a retried batch) writes two rows with the same idempotency key: the app role cannot read outbox.idempotency_key (at-least-once).
// Infrastructure failures are returned, so the handler reports an invocation error and SQS retries the batch (B46-4). The events Deps
// (catalogue) come from events.Configure.
func DeadRecorder(d db.DB, placement *tenancy.Placement, ws tenancy.WorkspaceResolver) (func(context.Context, queue.Delivery, error) error, error) {
	if d == nil || ws == nil {
		return nil, errors.New("adapters: DeadRecorder needs a DB and a WorkspaceResolver")
	}
	return func(ctx context.Context, m queue.Delivery, cause error) error {
		if m.Kind == "" {
			return fmt.Errorf("%w: malformed body", ErrDeadUnrecorded)
		}
		if m.WorkspaceID == uuid.Nil {
			return nil
		}
		if err := activeWorkspace(ctx, ws, m.WorkspaceID); err != nil {
			return err
		}
		ctx = reqctx.WithMeta(ctx, &reqctx.Meta{Origin: reqctx.Origin{Type: "system"}, ChainID: m.Meta.ChainID,
			ChainDepth: m.Meta.ChainDepth + 1, Clock: clock.From(ctx), Cost: new(reqctx.Cost)})
		ev := DeadEvent(m, cause)
		err := d.WithTx(ctx, db.TxOptions{Workspace: m.WorkspaceID, Placement: placement}, func(ctx context.Context, tx db.Tx) error {
			return events.Begin(ctx, tx, events.UnitOpts{}).Emit(ctx, ev)
		})
		if err != nil {
			return fmt.Errorf("adapters: record %s: %w", DeadEventType, err)
		}
		return nil
	}, nil
}

func activeWorkspace(ctx context.Context, ws tenancy.WorkspaceResolver, id uuid.UUID) error {
	w, err := ws.Resolve(ctx, id.String())
	switch {
	case errors.Is(err, tenancy.ErrWorkspaceNotFound):
		return fmt.Errorf("%w: unknown workspace", ErrDeadUnrecorded)
	case err != nil:
		return fmt.Errorf("adapters: resolve workspace: %w", err)
	case w.ID != id || w.Status != "active":
		return fmt.Errorf("%w: workspace is not active", ErrDeadUnrecorded)
	}
	return nil
}

// DeadEvent is the event of a delivery on its last receive: payload `queue, attempts, error, adapter` (the Z2 and F00 addenda). error is
// a fixed class code (deadClass), never the text of the cause: that text can carry secrets or personal data.
func DeadEvent(m queue.Delivery, cause error) events.Event {
	// one message is one entity: the id derives from the queue and the SQS message id
	id := uuid.NewSHA1(uuid.MustParse("6f1c6a3e-5d0e-4b8a-9a52-0d1c1f6c7b11"), []byte(m.Queue+"\x00"+m.ID))
	return events.Event{Type: DeadEventType, Entity: events.EntityRef{Type: "queue", ID: id}, Visibility: "internal",
		IdempotencyKey: events.IKExternal("sqs", m.Queue+":"+m.ID),
		Payload:        map[string]any{"v": 1, "queue": m.Queue, "attempts": m.Attempt, "error": deadClass(cause), "adapter": "sqs"}}
}

func deadClass(err error) string {
	switch {
	case errors.Is(err, queue.ErrBadMessage):
		return "bad_message"
	case queue.IsPermanent(err):
		return "permanent"
	case errors.Is(err, errNoTime):
		return "no_time"
	case errors.Is(err, errGroupSkipped):
		return "group_skipped"
	case errors.Is(err, errPanicked):
		return "panic"
	}
	return "handler_error"
}
