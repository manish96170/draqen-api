package events

import (
	"context"
	"errors"
)

// CatchUp brings one stream up to date from Postgres. It is stateless: the durable state of the stream (catch-up state, catchup_state.go) says where to
// read, and the call
//  1. takes the stream's lease (a caller that finds it taken raises the stream's request counter and returns: the holder does not let go before it has read
//     again after the last request it has seen),
//  2. reads the outbox rows above the cursor in pages, filtered by queue in SQL, and feeds every relayed row through Deliver (the inbox dedupes by event id,
//     so a handled row is a no-op and a missed one is handled now),
//  3. moves the tip over the contiguous prefix of rows it has seen handled, stopping below the first unrelayed row, and saves tip and cursor after every page,
//  4. ends by writing the back-off (2 s doubling to 60 s while an unrelayed row blocks, one hour at most) and releasing the lease.
//
// Every external call has its own timeout, the lease runs out by itself, and the call itself returns by its deadline even when a handler ignores its context:
// the pass runs in its own goroutine, and a pass that is given up is released (back-off started), refused every later write (its lease token is gone) and stops
// before its next Deliver. The handler call that was hanging may still complete later: a duplicate Deliver is absorbed by the inbox like any redelivery. An error
// is transient: the progress is kept and the work stays due (CatchUpDue). It returns how many references it fed.
func (d *Dispatcher) CatchUp(ctx context.Context, s CatchUpSignal) (n int, err error) {
	return d.catchStream(ctx, catchKey{s.Queue, s.Workspace})
}

// CatchUpDue runs the catch-up of up to limit streams that have work left: a pass that failed, ran out of budget or ended behind an unrelayed row, a request
// that arrived while another call read, a first sight that was never served, a holder that died. It applies the same lease and back-off rules as CatchUp, so
// it is safe to call from several processes. A hint is only raised by a delivery; this is the retry for when deliveries stop. Call it periodically (for
// example every ten seconds) from the worker. It returns how many streams it ran.
func (d *Dispatcher) CatchUpDue(ctx context.Context, limit int) (streams int, err error) {
	var keys []catchKey
	now := d.cfg.Clock.Now()
	if err = d.bounded(ctx, func(c context.Context) (e error) { keys, e = d.store.due(c, now, limit); return e }); err != nil {
		return 0, err
	}
	var errs []error
	for _, k := range keys {
		if ctx.Err() != nil {
			break
		}
		streams++
		if _, e := d.catchStream(ctx, k); e != nil {
			errs = append(errs, e)
			if errors.Is(e, ErrCatchUpBusy) {
				break // the process is full of passes: the rest waits for the next call
			}
		}
	}
	return streams, errors.Join(errs...)
}
