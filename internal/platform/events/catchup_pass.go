package events

import (
	"context"
	"encoding/json"

	"github.com/manish96170/draqen-api/internal/platform/obs"
)

func (d *Dispatcher) bounded(ctx context.Context, fn func(context.Context) error) error {
	c, cancel := context.WithTimeout(ctx, opTimeout)
	defer cancel()
	return fn(c)
}

// pass rechecks the abandoned positions, then scan reads from the durable cursor until the end of the stream or the pass budget. Before every Deliver and every page it stops if the call was given up.
func (d *Dispatcher) pass(ctx context.Context, r *catchRun) (outcome, error) {
	r.pendErr, r.attempts = nil, 0
	var cancel context.CancelFunc
	r.scope, cancel = recheckScope(ctx) // one budget, in time and in attempts, for the abandoned positions and the pending rows together
	defer cancel()
	gapErr := d.recheck(ctx, r) // the abandoned positions first, whatever the scan below does: a failing later row must not keep an earlier one from being delivered
	if err := r.stopped(ctx); err != nil {
		return outFailed, err
	}
	out, err := d.scan(ctx, r)
	if err == nil {
		if err = gapErr; err == nil {
			err = r.pendErr
		}
		if err != nil && out == outClean {
			out = outFailed // a handler that keeps failing: back off. A blocked pass stays blocked, so its expiry clock runs
		}
	}
	return out, err
}

func (d *Dispatcher) scan(ctx context.Context, r *catchRun) (outcome, error) {
	budget := passBudget
	if d.cfg.PassBudget > 0 {
		budget = d.cfg.PassBudget
	}
	pctx, cancel := context.WithTimeout(ctx, budget)
	defer cancel()
	st, k := &r.st, r.k
	if !st.Blocked { // a pass that starts at the tip reads every row above it
		st.FullAt, st.Fresh = d.cfg.Clock.Now().UnixMicro(), true
	}
	if err := d.settlePend(ctx, r, r.scope); err != nil {
		return outFailed, err
	}
	replayed := 0
	defer func() {
		if replayed > 0 && d.cfg.Metrics != nil {
			d.cfg.Metrics.Count(ctx, "consumer_catchup_bootstrap_replayed_total", float64(replayed), obs.Dim{Key: "queue", Value: k.queue})
		}
	}()
	if st.Cursor.Less(st.Tip) {
		st.Cursor = st.Tip
	}
	for pages := 0; ; pages++ {
		if err := r.stopped(ctx); err != nil {
			return outFailed, err
		}
		if pages > 0 && pctx.Err() != nil { // a pass always reads one page: out of budget it still moves forward
			return outUnfinished, nil
		}
		var page []outbound
		if err := d.bounded(ctx, func(c context.Context) (e error) { page, e = d.store.page(c, k, st.Cursor, catchupLimit); return e }); err != nil {
			return outFailed, err
		}
		for _, row := range page {
			if err := d.scanRow(ctx, r, row, &replayed); err != nil {
				return outFailed, err
			}
		}
		if len(page) > 0 {
			if err := d.savePage(ctx, r); err != nil {
				return outFailed, err
			}
		}
		if len(page) < catchupLimit {
			return d.complete(ctx, r)
		}
	}
}

func (r *catchRun) stopped(ctx context.Context) error {
	if r.state.Load() == runAbandoned {
		return errAbandoned
	}
	return ctx.Err()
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

// poison treats a relayed row whose handler fails like an unrelayed one: it blocks the tip at itself (tip safety), it is remembered with the pending rows (so the
// expiry records it as an abandoned position, and the clock that starts the expiry runs because the pass ends blocked), and the scan goes on, so the healthy rows behind
// it are handled. The pass fails at its end (back-off). Only a call that is over, or several failures in a row (a handler or database that is down, not a bad row) stop it.
func (d *Dispatcher) poison(ctx context.Context, r *catchRun, row outbound, err error) error {
	if e := r.stopped(ctx); e != nil {
		return e
	}
	r.startClock(d.cfg.Clock.Now()) // the expiry applies to failures as it does to unrelayed rows, also when the pass is cut short below
	if r.fails++; r.fails >= maxFeedFails {
		return err
	}
	r.st.Blocked, r.st.Cursor, r.pendErr = true, row.pos, err
	r.noteUnrelayed(row.pos)
	d.count(ctx, "consumer_catchup_poison_total", 1, r.k)
	return nil
}

// scanRow handles one row of a page: a relayed one is fed (and the tip moves over it while nothing blocks), an unrelayed one blocks the tip.
func (d *Dispatcher) scanRow(ctx context.Context, r *catchRun, row outbound, replayed *int) error {
	st := &r.st
	if !row.relayed {
		st.Blocked = true
		r.noteUnrelayed(row.pos)
		st.Cursor = row.pos
		return nil
	}
	if err := r.stopped(ctx); err != nil {
		return err
	}
	if err := d.feed(ctx, r.k, row); err != nil {
		return d.poison(ctx, r, row, err)
	}
	r.fails = 0
	r.n.Add(1)
	if st.Boot {
		*replayed++
	}
	if !st.Blocked {
		st.Tip = row.pos
	}
	st.Cursor = row.pos
	return nil
}
