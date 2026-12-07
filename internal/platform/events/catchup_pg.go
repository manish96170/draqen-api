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

// The catch-up reads the outbox rows of the stream (workspace, queue, group) in a range of positions as the system role (metadata columns only, like the
// relay), the unrelayed ones too, and feeds each relayed one that routes to the queue through Deliver: the inbox dedupes by event id, so an event the
// consumer already handled is a no-op and one it missed is handled now, in position order. An unrelayed row is not fed (it is in flight or waits for a resend
// and arrives by the transport) but it is known to exist, so it keeps the watch's tip below it until it has been seen. It never reads an envelope itself.
const (
	catchupLimit = 1000
	catchupPages = 5 // stream rows per call (5000); an unfinished pass resumes at its cursor, not at the tip
	// The read is bounded by workspace and position range ONLY. created_at is not near the neighbouring positions of a row (a time-keyed event carries its
	// occurrence time, a long transaction or a skewed clock the same), so no creation window may decide which positions the tip can pass.
	posExpr    = `(coalesce(sync_id, 0), seq, (extract(epoch from created_at) * 1000000)::bigint)`
	catchupSQL = `SELECT id, created_at, type, topics, coalesce(sync_id, 0), seq, (extract(epoch from created_at) * 1000000)::bigint, relayed_at IS NOT NULL FROM outbox WHERE ` + pred +
		` AND topics && $10::text[] AND ` + posExpr + ` > ($2::bigint, $3::int, $4::bigint) AND ` + posExpr + ` <= ($5::bigint, $6::int, $7::bigint) AND ($9::text = '' OR ordering_key = $9)
 ORDER BY coalesce(sync_id, 0), seq, created_at LIMIT $8`
)

// A call waits at most catchWait for the stream and one read of a page takes at most catchRead, so a stuck reader cannot hold the stream or the callers for ever.
var (
	catchWait = 30 * time.Second
	catchRead = 30 * time.Second
)

type catchCtx struct{}

// hint records the position of a handled delivery and, on a gap or a reorder, counts it and calls OnCatchUp. A delivery made by CatchUp itself
// raises nothing. The hint never decides whether a message is handled.
func (d *Dispatcher) hint(ctx context.Context, queue string, ws uuid.UUID, h *PosHint) {
	if h == nil || ctx.Value(catchCtx{}) != nil {
		return
	}
	sig, ok, lost := d.watch.observe(d.cfg.Clock.Now(), queue, ws, *h)
	if lost && d.cfg.Metrics != nil { // a gap older than an hour (or too wide) was given up: an operator replay or the sweep must find what never showed up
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

// CatchUp reads the stream's rows in the signal's range, feeds the relayed ones through Deliver and tells the watch what it found, so the tip moves over
// the rows that are now all handled. It returns how many references it fed. An error is transient: call it again, it resumes safely because of the inbox.
func (d *Dispatcher) CatchUp(ctx context.Context, s CatchUpSignal) (n int, err error) {
	ctx = context.WithValue(ctx, catchCtx{}, true)
	st := d.watch.join(s.Queue, s.Workspace, s.Group, s.From, s.To)
	wctx, cancel := context.WithTimeout(ctx, catchWait)
	err = d.watch.enter(wctx, st)
	cancel()
	if err != nil { // the caller's context or the limit ended the wait: the range is kept for the next call
		d.watch.abandon(st, s.From)
		return 0, failure("catch-up wait", err)
	}
	defer d.watch.leave(st) // after verify, also on a panic: a stale or failed call still owns the stream until it has ended
	var seen []catchRow
	from, p := d.watch.begin(st, s.From)
	upTo, complete, finished := from, false, false
	defer func() {
		if lost := d.watch.verify(st, p, seen, upTo, complete, !finished); lost > 0 && d.cfg.Metrics != nil {
			d.cfg.Metrics.Count(ctx, "consumer_catchup_unresolved_total", float64(lost), obs.Dim{Key: "queue", Value: s.Queue})
		}
	}()
	for p := 0; p < catchupPages; p++ {
		page, err := d.catchPage(ctx, s, from)
		if err != nil {
			return n, err
		}
		for _, r := range page {
			if r.relayed {
				body, _ := json.Marshal(ref{V: 1, OutboxID: r.id, CreatedAt: r.created.UTC(), Type: r.typ})
				if err := d.Deliver(ctx, s.Queue, s.Workspace, DispatchKind, body); err != nil {
					return n, err
				}
				n++
			}
			seen, upTo = append(seen, catchRow{r.pos, r.relayed}), r.pos
		}
		if len(page) < catchupLimit {
			upTo, complete = s.To, true
			break
		}
		from = page[len(page)-1].pos
	}
	finished = true
	return n, nil
}

type outbound struct {
	id      uuid.UUID
	created time.Time
	typ     string
	topics  []string
	pos     Position
	relayed bool
}

func (d *Dispatcher) catchPage(ctx context.Context, s CatchUpSignal, from Position) (out []outbound, err error) {
	ctx, cancel := context.WithTimeout(ctx, catchRead)
	defer cancel()
	err = d.cfg.DB.WithTx(ctx, db.TxOptions{System: true, ReadOnly: true, Placement: d.cfg.Placement}, func(ctx context.Context, tx db.Tx) error {
		out = nil
		return sqlRows(ctx, tx, catchupSQL, []any{nilUUID(s.Workspace), from.SyncID, from.Seq, from.Micros, s.To.SyncID, s.To.Seq, s.To.Micros, catchupLimit, s.Group, topicsOf(s.Queue)}, func(rows pgx.Rows) error {
			var c outbound
			if e := rows.Scan(&c.id, &c.created, &c.typ, &c.topics, &c.pos.SyncID, &c.pos.Seq, &c.pos.Micros, &c.relayed); e != nil {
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
