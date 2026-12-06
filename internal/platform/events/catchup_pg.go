package events

import (
	"context"
	"encoding/json"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/obs"
)

// The catch-up reads the relayed outbox rows of the workspace between two positions as the system role (metadata columns only, like the relay) and
// feeds each one that routes to the queue through Deliver: the inbox dedupes by event id, so an event the consumer already handled is a no-op and one
// it missed is handled now, in position order. It never reads an envelope itself. Only rows marked relayed are read: a row that is claimed by a
// relay but not yet marked is in flight (or waits for a resend) and arrives by the transport; the watch keeps that gap open and signals again later.
const (
	catchupLimit = 200
	posExpr      = `(coalesce(sync_id, 0), seq, (extract(epoch from created_at) * 1000000)::bigint)`
	catchupSQL   = `SELECT id, created_at, type, topics, coalesce(sync_id, 0), seq, (extract(epoch from created_at) * 1000000)::bigint FROM outbox WHERE ` + pred +
		` AND relayed_at IS NOT NULL AND ` + posExpr + ` > ($2::bigint, $3::int, $4::bigint) AND ` + posExpr + ` <= ($5::bigint, $6::int, $7::bigint) AND ($9::text = '' OR ordering_key = $9)
 ORDER BY coalesce(sync_id, 0), seq, created_at LIMIT $8`
)

type catchCtx struct{}

// hint records the position of a handled delivery and, on a gap or a reorder, counts it and calls OnCatchUp. A delivery made by CatchUp itself
// raises nothing. The hint never decides whether a message is handled.
func (d *Dispatcher) hint(ctx context.Context, queue string, ws, id uuid.UUID, h *PosHint) {
	if h == nil || ctx.Value(catchCtx{}) != nil {
		return
	}
	sig, ok, lost := d.watch.observe(d.cfg.Clock.Now(), queue, ws, id, *h)
	if lost && d.cfg.Metrics != nil { // the gap used up its retries (or overflowed): the missing event never showed up, an operator replay or the sweep must find it
		d.cfg.Metrics.Count(ctx, "consumer_catchup_unresolved_total", 1, obs.Dim{Key: "queue", Value: queue})
	}
	if !ok {
		return
	}
	if d.cfg.Metrics != nil {
		d.cfg.Metrics.Count(ctx, "consumer_catchup_needed_total", 1, obs.Dim{Key: "queue", Value: queue}, obs.Dim{Key: "reason", Value: sig.Reason})
	}
	if d.cfg.OnCatchUp != nil {
		d.cfg.OnCatchUp(ctx, sig)
	}
}

// CatchUp delivers every relayed event of the signal's range that this consumer has not handled yet and returns how many references it fed through
// Deliver. An error is transient: call it again, it resumes safely because of the inbox.
func (d *Dispatcher) CatchUp(ctx context.Context, s CatchUpSignal) (int, error) {
	ctx = context.WithValue(ctx, catchCtx{}, true)
	from, n := s.From, 0
	for {
		page, err := d.catchPage(ctx, s, from)
		if err != nil {
			return n, err
		}
		for _, p := range page {
			if !routesTo(p.topics, s.Queue) {
				continue
			}
			body, _ := json.Marshal(ref{V: 1, OutboxID: p.id, CreatedAt: p.created.UTC(), Type: p.typ})
			if err := d.Deliver(ctx, s.Queue, s.Workspace, DispatchKind, body); err != nil {
				return n, err
			}
			n++
			d.watch.learn(s.Queue, s.Workspace, s.Group, p.id)
		}
		if len(page) < catchupLimit {
			return n, nil
		}
		from = page[len(page)-1].pos
	}
}

type catchRow struct {
	id      uuid.UUID
	created time.Time
	typ     string
	topics  []string
	pos     Position
}

func (d *Dispatcher) catchPage(ctx context.Context, s CatchUpSignal, from Position) (out []catchRow, err error) {
	err = d.cfg.DB.WithTx(ctx, db.TxOptions{System: true, ReadOnly: true, Placement: d.cfg.Placement}, func(ctx context.Context, tx db.Tx) error {
		out = nil
		return sqlRows(ctx, tx, catchupSQL, []any{nilUUID(s.Workspace), from.SyncID, from.Seq, from.Micros, s.To.SyncID, s.To.Seq, s.To.Micros, catchupLimit, s.Group}, func(rows pgx.Rows) error {
			var c catchRow
			if e := rows.Scan(&c.id, &c.created, &c.typ, &c.topics, &c.pos.SyncID, &c.pos.Seq, &c.pos.Micros); e != nil {
				return e
			}
			out = append(out, c)
			return nil
		})
	})
	if err != nil {
		return nil, failure("catch-up read", err)
	}
	return out, nil
}
