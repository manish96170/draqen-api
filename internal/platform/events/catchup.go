package events

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/manish96170/draqen-api/internal/platform/ids"
	"github.com/manish96170/draqen-api/internal/platform/obs"
)

// CatchUp brings one stream up to date from Postgres. It is stateless: the durable state of the stream (catch-up state, catchup_state.go) says where to
// read, and the call
//  1. takes the stream's lease (a caller that finds it taken marks the state "read once more" and returns: the holder does not let go before it has read again),
//  2. reads the outbox rows above the cursor in pages, filtered by queue and group in SQL, and feeds every relayed row through Deliver (the inbox dedupes by
//     event id, so a handled row is a no-op and a missed one is handled now),
//  3. moves the tip over the contiguous prefix of rows it has seen handled, stopping below the first unrelayed row, and saves tip and cursor after every page,
//  4. ends by writing the back-off (2 s doubling to 60 s while an unrelayed row blocks, one hour at most) and releasing the lease.
//
// Every external call has its own timeout and the lease runs out by itself, so a stuck database or handler holds nothing for long. An error is transient:
// the progress is kept and the next call continues. It returns how many references it fed.
func (d *Dispatcher) CatchUp(ctx context.Context, s CatchUpSignal) (n int, err error) {
	k := catchKey{s.Queue, s.Workspace}
	ctx, cancel := context.WithTimeout(context.WithValue(ctx, catchCtx{}, true), catchupCall)
	defer cancel()
	token := ids.New().String()
	var st catchState
	var res leaseResult
	if err = d.bounded(ctx, func(c context.Context) (e error) {
		st, res, e = d.store.lease(c, k, token, d.cfg.Clock.Now(), true)
		return e
	}); err != nil || res != leaseOK {
		return 0, err
	}
	out, held := outFailed, true
	defer func() { // a panic leaves the lease released too
		if held {
			_ = d.release(ctx, k, token, &st, out, 0)
		}
	}()
	for round := 0; ; round++ {
		if out, err = d.pass(ctx, k, token, &st, &n); err != nil && errors.Is(err, errLeaseLost) {
			held = false
			return n, err
		}
		reruns := maxReruns - round
		if err != nil {
			reruns = 0 // a failed pass lets go: it must not hold the lease for a second read
		}
		again, ferr := d.finishRound(ctx, k, token, &st, out, reruns)
		held = false
		if err == nil {
			err = ferr
		}
		if err != nil || !again {
			return n, err
		}
		held = true
	}
}

func (d *Dispatcher) finishRound(ctx context.Context, k catchKey, token string, st *catchState, out outcome, reruns int) (again bool, err error) {
	now, snap := d.cfg.Clock.Now(), *st
	err = d.bounded(context.WithoutCancel(ctx), func(c context.Context) (e error) {
		again, e = d.store.finish(c, k, token, now, reruns, func(final bool) catchState { return snap.ended(now, out, final) })
		return e
	})
	return again, err
}

func (d *Dispatcher) release(ctx context.Context, k catchKey, token string, st *catchState, out outcome, reruns int) error {
	_, err := d.finishRound(ctx, k, token, st, out, reruns)
	return err
}

func (d *Dispatcher) bounded(ctx context.Context, fn func(context.Context) error) error {
	c, cancel := context.WithTimeout(ctx, opTimeout)
	defer cancel()
	return fn(c)
}

// pass reads from the durable cursor until the end of the stream or the pass budget.
func (d *Dispatcher) pass(ctx context.Context, k catchKey, token string, st *catchState, n *int) (outcome, error) {
	pctx, cancel := context.WithTimeout(ctx, passBudget)
	defer cancel()
	var since time.Time
	if st.Boot {
		since = d.cfg.Clock.Now().Add(-bootWindow)
	}
	if st.Cursor.Less(st.Tip) {
		st.Cursor = st.Tip
	}
	resumed := st.Tip.Less(st.Cursor) // continues a pass an earlier call left behind: what it saw blocked may be relayed by now
	for {
		if err := ctx.Err(); err != nil {
			return outFailed, err
		}
		if pctx.Err() != nil {
			return outUnfinished, nil
		}
		var page []outbound
		if err := d.bounded(ctx, func(c context.Context) (e error) {
			page, e = d.store.page(c, k, st.Cursor, since, catchupLimit)
			return e
		}); err != nil {
			return outFailed, err
		}
		for _, r := range page {
			if r.relayed {
				if err := d.feed(ctx, k, r); err != nil {
					return outFailed, err
				}
				*n++
				if !st.Blocked {
					st.Tip = r.pos
				}
			} else {
				st.Blocked = true
			}
			st.Cursor = r.pos
		}
		if len(page) > 0 {
			var ok bool
			now := d.cfg.Clock.Now()
			if err := d.bounded(ctx, func(c context.Context) (e error) { ok, e = d.store.save(c, k, token, now, *st); return e }); err != nil {
				return outFailed, err
			}
			if !ok {
				return outFailed, errLeaseLost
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
