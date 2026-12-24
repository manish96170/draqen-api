package queue

import (
	"context"
	"fmt"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/events"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

// The job.* events (events.md 3.23) and system.dlq_message_received (RULE-22) are staged on the SAME transaction as the state change, by
// events.Unit, and flushed by db.WithTx before commit (DEC-2: the sync_id is the last allocation): a crash, a refused event or a failed
// outbox insert rolls the transition back, so the state and its event are never apart. job.started rides on the payload load transaction.
// A system job (no workspace) has no tenant event stream: its dead row and job_dead_total are the durable record (owner decision).

const eventKindSQL = `SELECT coalesce(event_kind, '') FROM job_kinds WHERE key = $1`

// lifeCtx carries the system meta of the transition: chain id and depth+1 (RULE-23) and the clock the events stamp.
func (p *PG) lifeCtx(ctx context.Context, l Life) context.Context {
	meta := &reqctx.Meta{Origin: reqctx.Origin{Type: "system"}, ChainID: l.Meta.ChainID, ChainDepth: l.Meta.ChainDepth + 1, Clock: p.clk, Cost: new(reqctx.Cost)}
	return reqctx.WithMeta(ctx, meta)
}

func (p *PG) lifeTx(ctx context.Context, tx db.Tx, l Life) error {
	if l.Workspace != uuid.Nil {
		if err := p.emitLife(ctx, tx, l); err != nil {
			return err
		}
	}
	if p.cfg.OnLife != nil {
		return safeLife(ctx, p.cfg.OnLife, tx, l)
	}
	return nil
}

func safeLife(ctx context.Context, f func(context.Context, db.Tx, Life) error, tx db.Tx, l Life) (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("queue: life hook panicked (%T)", r)
		}
	}()
	return f(ctx, tx, l)
}

func (p *PG) emitLife(ctx context.Context, tx db.Tx, l Life) error {
	if l.Event == "failed" || l.Event == "deferred" {
		return nil
	}
	var eventKind string
	if err := rowSQL(ctx, tx, eventKindSQL, l.Kind).Scan(&eventKind); err != nil {
		return fmt.Errorf("queue: load kind: %w", err)
	}
	evs := lifeEvents(l, eventKind)
	if len(evs) == 0 {
		return nil
	}
	u := events.Begin(ctx, tx, events.UnitOpts{})
	for _, ev := range evs {
		if err := u.Emit(ctx, ev); err != nil {
			return fmt.Errorf("queue: emit %s: %w", ev.Type, err)
		}
	}
	return nil
}

func lifeEvents(l Life, eventKind string) (out []events.Event) {
	ref := events.EntityRef{Type: "job", ID: l.ID}
	mk := func(typ string, p map[string]any) events.Event {
		p["v"] = 1
		return events.Event{Type: typ, Entity: ref, Payload: p, Visibility: "internal", IdempotencyKey: events.IKSync(0, 1)}
	}
	loud := eventKind != ""
	switch l.Event {
	case "started":
		if loud {
			out = append(out, mk("job.started", map[string]any{"job": map[string]any{"id": l.ID, "kind": eventKind}}))
		}
	case "completed":
		if loud {
			out = append(out, mk("job.completed", map[string]any{"job_id": l.ID, "kind": eventKind, "duration_s": int(l.Duration.Seconds())}))
		}
	case "dead":
		if loud {
			out = append(out, mk("job.failed", map[string]any{"job_id": l.ID, "kind": eventKind, "error_code": l.Err, "attempts": l.Attempt}))
		}
		out = append(out, mk("system.dlq_message_received", map[string]any{"queue": l.Queue, "job_id": l.ID, "attempts": l.Attempt, "error": l.Err}))
	}
	return out
}
