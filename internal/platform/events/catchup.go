package events

import (
	"context"
	"errors"
	"fmt"
	"sync/atomic"
	"time"

	"github.com/manish96170/draqen-api/internal/platform/ids"
	"github.com/manish96170/draqen-api/internal/platform/obs"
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

type panicked struct{ v any }

func (panicked) Error() string { return "events: catch-up handler panicked" }

// catchRun is the pass of one call. It is owned by its goroutine; the caller only reads n and sets abandoned.
type catchRun struct {
	d         *Dispatcher
	k         catchKey
	token     string
	st        catchState
	n         atomic.Int64
	abandoned atomic.Bool
	unrel     []Position // unrelayed rows the read under way found (bounded)
	unrelMore int
}

func (d *Dispatcher) catchStream(ctx context.Context, k catchKey) (int, error) {
	ctx, cancel := context.WithTimeout(context.WithValue(ctx, catchCtx{}, true), catchupCall)
	defer cancel()
	r := &catchRun{d: d, k: k, token: ids.New().String()}
	var res leaseResult
	if err := d.bounded(ctx, func(c context.Context) (e error) {
		r.st, res, e = d.store.lease(c, k, r.token, d.cfg.Clock.Now(), true)
		return e
	}); err != nil || res != leaseOK {
		return 0, err
	}
	if !d.takeSlot() { // too many passes (orphans included) in this process: fail fast, back off, never wait for a connection
		_, _ = d.finishRound(ctx, k, r.token, &r.st, outFailed, 0)
		d.count(ctx, "consumer_catchup_rejected_total", 1, k)
		return 0, ErrCatchUpBusy
	}
	done := make(chan error, 1)
	go func() {
		defer d.inflight.Add(-1) // the slot is held until the pass has really finished, an abandoned one included
		defer func() {
			if r.abandoned.Load() {
				d.orphans.Add(-1)
			}
		}()
		defer func() {
			if p := recover(); p != nil { // a panic leaves the lease released and the back-off started
				_, _ = d.finishRound(ctx, k, r.token, &r.st, outFailed, 0)
				done <- panicked{p}
			}
		}()
		done <- r.rounds(ctx)
	}()
	var err error
	select {
	case err = <-done:
	case <-ctx.Done():
		t := time.NewTimer(abandonGrace)
		defer t.Stop()
		select {
		case err = <-done:
		case <-t.C:
			d.orphans.Add(1)
			r.abandoned.Store(true)
			err = d.abandon(ctx, k, r.token)
		}
	}
	if p, ok := err.(panicked); ok {
		panic(p.v)
	}
	return int(r.n.Load()), err
}

// abandon releases the lease of a pass that is hung in a handler, from the state that was saved (the pass saves after every page), and starts the back-off.
func (d *Dispatcher) abandon(ctx context.Context, k catchKey, token string) error {
	now := d.cfg.Clock.Now()
	_ = d.bounded(context.WithoutCancel(ctx), func(c context.Context) error {
		_, e := d.store.finish(c, k, token, now, 0, func(cur catchState, _ bool) catchState { return cur.ended(now, outFailed, true) })
		return e
	})
	if d.cfg.Metrics != nil {
		d.cfg.Metrics.Count(ctx, "consumer_catchup_abandoned_total", 1, obs.Dim{Key: "queue", Value: k.queue})
	}
	return fmt.Errorf("events: catch-up gave up a pass that did not return: %w", errors.Join(errAbandoned, ctx.Err()))
}

var errAbandoned = errors.New("events: catch-up pass abandoned")

func (r *catchRun) rounds(ctx context.Context) error {
	for round := 0; ; round++ {
		out, err := r.d.pass(ctx, r)
		if errors.Is(err, errLeaseLost) || r.abandoned.Load() {
			return err
		}
		reruns := maxReruns - round
		if err != nil {
			reruns = 0 // a failed pass lets go: it must not hold the lease for a second read
		}
		again, ferr := r.d.finishRound(ctx, r.k, r.token, &r.st, out, reruns)
		if err == nil {
			err = ferr
		}
		if err != nil || !again {
			return err
		}
	}
}

func (d *Dispatcher) finishRound(ctx context.Context, k catchKey, token string, st *catchState, out outcome, reruns int) (again bool, err error) {
	now, snap := d.cfg.Clock.Now(), *st
	err = d.bounded(context.WithoutCancel(ctx), func(c context.Context) (e error) {
		again, e = d.store.finish(c, k, token, now, reruns, func(_ catchState, final bool) catchState { return snap.ended(now, out, final) })
		return e
	})
	return again, err
}
