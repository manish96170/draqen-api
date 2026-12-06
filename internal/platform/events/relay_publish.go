package events

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

type ref struct {
	V         int       `json:"v"`
	OutboxID  uuid.UUID `json:"outbox_id"`
	CreatedAt time.Time `json:"created_at"`
	Type      string    `json:"type"`
	Pos       *PosHint  `json:"pos,omitempty"` // position hint of the acked relay (ModeFencedPG), absent otherwise
}

func (r *PGRelay) publish(ctx context.Context, ws uuid.UUID, o outRow) error {
	body, err := json.Marshal(ref{V: 1, OutboxID: o.id, CreatedAt: o.created.UTC(), Type: o.typ})
	if err != nil {
		return err
	}
	msgs := make([]Dispatch, 0, len(o.topics))
	for _, t := range o.topics {
		rt, err := RouteOf(t)
		if err != nil {
			return err
		}
		m := Dispatch{Queue: rt.Queue, Workspace: ws, Payload: body, DedupeKey: o.id.String() + ":" + rt.Queue, SyncID: o.syncID, Seq: o.seq, CreatedMicros: o.created.UnixMicro()}
		if rt.Grouped {
			m.GroupKey = o.order
		}
		msgs = append(msgs, m)
	}
	if len(msgs) == 0 {
		return nil
	}
	return r.cfg.Publisher.Publish(ctx, msgs...)
}

func (r *PGRelay) mark(ctx context.Context, tx db.Tx, ws uuid.UUID, rows []outRow) error {
	ids, ats := make([]uuid.UUID, len(rows)), make([]time.Time, len(rows))
	for i, o := range rows {
		ids[i], ats[i] = o.id, o.created
	}
	n, err := sqlExec(ctx, tx, markSQL, nilUUID(ws), ids, ats)
	if err == nil && n != int64(len(rows)) { // rows a stale fenced settle marked meanwhile count as relayed; any other shortfall is an error
		var done int
		if err = sqlRow(ctx, tx, markedSQL, nilUUID(ws), ids, ats).Scan(&done); err == nil && n+int64(done) != int64(len(rows)) {
			err = fmt.Errorf("marked %d of %d rows", n, len(rows))
		}
	}
	return err
}

// fail records a failed row (attempts, next_attempt_at with doubling back-off up to MaxBack) in a transaction of its own, because the one that
// failed is rolled back. It is best effort: when it cannot run, the row is simply retried at the next pass.
func (r *PGRelay) fail(ctx context.Context, ws uuid.UUID, o outRow) {
	if ctx.Err() != nil {
		return
	}
	err := r.cfg.DB.WithTx(ctx, r.txOpts(ws), func(ctx context.Context, tx db.Tx) error {
		_, e := sqlExec(ctx, tx, failSQL, nilUUID(ws), o.id, o.created, r.cfg.MaxBack.Seconds(), r.cfg.Backoff.Seconds())
		return e
	})
	if err != nil {
		r.count(ctx, "relay_fail_record_errors_total", 1)
	}
}
