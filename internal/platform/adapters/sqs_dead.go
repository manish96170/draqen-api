package adapters

import (
	"context"
	"fmt"
	"strings"
	"unicode/utf8"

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

const maxDeadError = 256

// DeadRecorder returns the SQSOptions.OnDead of an SQS worker: it stages DeadEventType on a transaction of its own and commits it. A
// message of a workspace is recorded on the tenant stream; a system message (no workspace) has no tenant stream, like a dead jobs row, and
// is not recorded here (OPEN: the workspace-less event). A message recorded twice (a retried batch) writes two rows with the same
// idempotency key and entity id: the app role cannot read outbox.idempotency_key, so there is no cheap check, and the event is at-least-once
// (OPEN: a unique index or a SELECT grant would make it exactly once). Any failure is returned, so the handler reports an invocation error and SQS retries the whole batch (B46-4); the
// consumer of the DLQ must tolerate a redrive whose event was never recorded. The events Deps (catalogue) come from events.Configure.
func DeadRecorder(d db.DB, placement *tenancy.Placement) func(context.Context, queue.Delivery, error) error {
	return func(ctx context.Context, m queue.Delivery, cause error) error {
		if m.WorkspaceID == uuid.Nil {
			return nil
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
	}
}

// DeadEvent is the event of a delivery on its last receive: payload `queue, attempts, error, adapter` (the Z2 and F00 addenda).
func DeadEvent(m queue.Delivery, cause error) events.Event {
	msg := ""
	if cause != nil {
		msg = cause.Error()
	}
	// one message is one entity: the id derives from the queue and the SQS message id
	id := uuid.NewSHA1(uuid.MustParse("6f1c6a3e-5d0e-4b8a-9a52-0d1c1f6c7b11"), []byte(m.Queue+"\x00"+m.ID))
	return events.Event{Type: DeadEventType, Entity: events.EntityRef{Type: "queue", ID: id}, Visibility: "internal",
		IdempotencyKey: events.IKExternal("sqs", m.Queue+":"+m.ID),
		Payload:        map[string]any{"v": 1, "queue": m.Queue, "attempts": m.Attempt, "error": cut(msg), "adapter": "sqs"}}
}

func cut(s string) string {
	s = strings.ToValidUTF8(s, "")
	if len(s) <= maxDeadError {
		return s
	}
	n := maxDeadError
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n]
}
