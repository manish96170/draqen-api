package events

import (
	"context"
	"encoding/json"
	"time"

	"github.com/manish96170/draqen-api/internal/platform/obs"
)

func (d *Dispatcher) bounded(ctx context.Context, fn func(context.Context) error) error {
	c, cancel := context.WithTimeout(ctx, opTimeout)
	defer cancel()
	return fn(c)
}

// pass reads from the durable cursor until the end of the stream or the pass budget. Before every Deliver and every page it stops if the call was given up.
func (d *Dispatcher) pass(ctx context.Context, r *catchRun) (outcome, error) {
	pctx, cancel := context.WithTimeout(ctx, passBudget)
	defer cancel()
	st, k := &r.st, r.k
	replayed := 0
	defer func() {
		if replayed > 0 && d.cfg.Metrics != nil {
			d.cfg.Metrics.Count(ctx, "consumer_catchup_bootstrap_replayed_total", float64(replayed), obs.Dim{Key: "queue", Value: k.queue})
		}
	}()
	if st.Cursor.Less(st.Tip) {
		st.Cursor = st.Tip
	}
	resumed := st.Tip.Less(st.Cursor) // continues a pass an earlier call left behind: what it saw blocked may be relayed by now
	for {
		if err := r.stopped(ctx); err != nil {
			return outFailed, err
		}
		if pctx.Err() != nil {
			return outUnfinished, nil
		}
		var page []outbound
		if err := d.bounded(ctx, func(c context.Context) (e error) { page, e = d.store.page(c, k, st.Cursor, catchupLimit); return e }); err != nil {
			return outFailed, err
		}
		for _, row := range page {
			if row.relayed {
				if err := r.stopped(ctx); err != nil {
					return outFailed, err
				}
				if err := d.feed(ctx, k, row); err != nil {
					return outFailed, err
				}
				r.n.Add(1)
				if st.Boot {
					replayed++
				}
				if !st.Blocked {
					st.Tip = row.pos
				}
			} else {
				st.Blocked = true
			}
			st.Cursor = row.pos
		}
		if len(page) > 0 {
			if err := d.savePage(ctx, r); err != nil {
				return outFailed, err
			}
		}
		if len(page) < catchupLimit {
			if resumed && st.Blocked {
				st.Cursor, st.Blocked, resumed = st.Tip, false, false // the blocker is stale: read again from the tip before judging
				continue
			}
			return d.complete(ctx, k, st), nil
		}
	}
}

func (r *catchRun) stopped(ctx context.Context) error {
	if r.abandoned.Load() {
		return errAbandoned
	}
	return ctx.Err()
}

// complete closes a pass that read the stream to its end. An unrelayed row blocks the tip until it is relayed, up to one hour from the first pass that was
// blocked by one (then it is given up and counted); the next pass starts again at the tip, so rows relayed meanwhile below the cursor are seen.
func (d *Dispatcher) complete(ctx context.Context, k catchKey, st *catchState) outcome {
	out, now := outClean, d.cfg.Clock.Now()
	if st.Blocked {
		out = outUnresolved
		if st.GapSince != 0 && now.Sub(time.UnixMicro(st.GapSince)) > gapMaxAge {
			out, st.Tip = outClean, st.Cursor
			if d.cfg.Metrics != nil {
				d.cfg.Metrics.Count(ctx, "consumer_catchup_unresolved_total", 1, obs.Dim{Key: "queue", Value: k.queue})
			}
		}
	}
	st.Cursor, st.Blocked, st.Boot = st.Tip, false, false
	return out
}

func (d *Dispatcher) feed(ctx context.Context, k catchKey, r outbound) error {
	body, _ := json.Marshal(ref{V: 1, OutboxID: r.id, CreatedAt: r.created.UTC(), Type: r.typ})
	err := d.bounded(ctx, func(c context.Context) error { return d.deliver(c, k.queue, k.ws, DispatchKind, body) })
	if IsPermanent(err) { // no retry can fix it: the consumer's dead-letter path owns it, the stream does not wait on it
		if d.cfg.Metrics != nil {
			d.cfg.Metrics.Count(ctx, "consumer_catchup_permanent_total", 1, obs.Dim{Key: "queue", Value: k.queue})
		}
		return nil
	}
	return err
}

// savePage records tip and cursor; a holder whose lease was taken over is refused.
func (d *Dispatcher) savePage(ctx context.Context, r *catchRun) (err error) {
	var ok bool
	now := d.cfg.Clock.Now()
	if err = d.bounded(ctx, func(c context.Context) (e error) { ok, e = d.store.save(c, r.k, r.token, now, r.st); return e }); err == nil && !ok {
		err = errLeaseLost
	}
	return err
}
