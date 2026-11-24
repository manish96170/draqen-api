package jobs

import (
	"context"
	"fmt"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/events"
	"github.com/manish96170/draqen-api/internal/platform/queue"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

// Lifecycle returns the queue.PGConfig.OnLife hook that emits the job.* events (events.md 3.23) after a transition committed, in a tenant
// transaction with the system actor of the workspace: job.started and job.completed for kinds with an event_kind, job.failed when the
// row went dead, and system.dlq_message_received for every dead row of a workspace (RULE-22). Silent kinds emit no job.* event.
// The state change is already committed when the event is written (the system role cannot emit into a tenant transaction): a crash in
// between loses the event, never the state. Open question for the owner. System jobs (no workspace) emit nothing.
func Lifecycle(d db.DB, clk clock.Clock) func(context.Context, queue.Life) error {
	return func(ctx context.Context, l queue.Life) error {
		if l.Workspace == uuid.Nil || l.Event == "failed" {
			return nil
		}
		var k Kind
		if err := d.WithTx(ctx, db.TxOptions{System: true, ReadOnly: true}, func(ctx context.Context, tx db.Tx) (err error) {
			k, err = LoadKind(ctx, tx, l.Kind)
			return err
		}); err != nil {
			return err
		}
		evs := lifeEvents(l, k)
		if len(evs) == 0 {
			return nil
		}
		meta := &reqctx.Meta{Origin: reqctx.Origin{Type: "system"}, ChainID: l.Meta.ChainID, ChainDepth: l.Meta.ChainDepth + 1, Clock: clk, Cost: new(reqctx.Cost)}
		ctx = reqctx.WithMeta(ctx, meta)
		return d.WithTx(ctx, db.TxOptions{Workspace: l.Workspace}, func(ctx context.Context, tx db.Tx) error {
			u := events.Begin(ctx, tx, events.UnitOpts{})
			for _, ev := range evs {
				if err := u.Emit(ctx, ev); err != nil {
					return fmt.Errorf("jobs: emit %s: %w", ev.Type, err)
				}
			}
			return nil
		})
	}
}

func lifeEvents(l queue.Life, k Kind) (out []events.Event) {
	ref := events.EntityRef{Type: "job", ID: l.ID}
	mk := func(typ string, p map[string]any) events.Event {
		p["v"] = 1
		return events.Event{Type: typ, Entity: ref, Payload: p, Visibility: "internal", IdempotencyKey: events.IKSync(0, 1)}
	}
	loud := k.EventKind != ""
	switch l.Event {
	case "started":
		if loud {
			out = append(out, mk("job.started", map[string]any{"job": map[string]any{"id": l.ID, "kind": k.EventKind}}))
		}
	case "completed":
		if loud {
			out = append(out, mk("job.completed", map[string]any{"job_id": l.ID, "kind": k.EventKind, "duration_s": int(l.Duration.Seconds())}))
		}
	case "dead":
		if loud {
			out = append(out, mk("job.failed", map[string]any{"job_id": l.ID, "kind": k.EventKind, "error_code": l.Err, "attempts": l.Attempt}))
		}
		out = append(out, mk("system.dlq_message_received", map[string]any{"queue": l.Queue, "job_id": l.ID, "attempts": l.Attempt, "error": l.Err}))
	}
	return out
}
