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

type panicked struct{ v any }

func (panicked) Error() string { return "events: catch-up handler panicked" }

// A run is decided once: its goroutine finishes it (runDone) or the call gives it up (runAbandoned), whichever wins the compare-and-swap, and only that side
// accounts for it, so an abandoned pass is counted as an orphan exactly until its goroutine really ends.
const (
	runRunning int32 = iota
	runDone
	runAbandoned
)

// catchRun is the pass of one call. It is owned by its goroutine; the caller only reads n and decides the state.
type catchRun struct {
	d         *Dispatcher
	k         catchKey
	token     string
	st        catchState
	n         atomic.Int64
	state     atomic.Int32
	fails     int             // consecutive handler failures of this pass
	parent    context.Context // the time the rechecks of this pass may use, one budget for all of them (nil: almost no time, probe mode)
	share     time.Duration   // its length
	gapFeeds  int             // Deliver attempts left to the abandoned positions in this pass
	pendFeeds int             // and to the pending rows (their settlements at the start and at the end of the pass)
	probe     int             // probe mode: which family is probed (probeGaps, probePend, none = 0)
	probeOK   bool            // the probe query ran
	pendErr   error           // a pending row whose handler failed in this pass: the pass fails after its scan
	orphanID  atomic.Uint64
}

func (d *Dispatcher) catchStream(ctx context.Context, k catchKey) (int, error) {
	ctx, cancel := context.WithTimeout(context.WithValue(ctx, catchCtx{}, true), catchupCall)
	defer cancel()
	lim := d.limiter()
	d.count(ctx, "consumer_catchup_orphans_leaked_total", lim.reportLeaks(d.cfg.Clock.Now()), k)
	r := &catchRun{d: d, k: k, token: ids.New().String()}
	var res leaseResult
	if err := d.bounded(ctx, func(c context.Context) (e error) {
		r.st, res, e = d.store.lease(c, k, r.token, d.cfg.Clock.Now(), true)
		return e
	}); err != nil || res != leaseOK {
		return 0, err
	}
	if !lim.take() { // too many passes (orphans included) on this pool: fail fast, back off, never wait for a connection
		_, _ = d.finishRound(ctx, k, r.token, &r.st, outFailed, 0)
		d.count(ctx, "consumer_catchup_rejected_total", 1, k)
		return 0, ErrCatchUpBusy
	}
	done := make(chan error, 1)
	go r.run(ctx, lim, done)
	var err error
	select {
	case err = <-done:
	case <-ctx.Done():
		t := time.NewTimer(abandonGrace)
		defer t.Stop()
		select {
		case err = <-done:
		case <-t.C:
			r.orphanID.Store(lim.addOrphan(d.cfg.Clock.Now()))
			if r.state.CompareAndSwap(runRunning, runAbandoned) {
				err = d.abandon(ctx, k, r.token)
			} else { // the pass ended while the call decided: nothing is abandoned
				lim.removeOrphan(r.orphanID.Load())
				err = <-done
			}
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
		if errors.Is(err, errLeaseLost) || r.state.Load() == runAbandoned {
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

// run is the goroutine of a call: the rounds, then the end of the run. The run is decided and the slot given back BEFORE the caller hears of the result (an abandoned
// pass keeps its slot until here): a call that follows one that has returned never finds the slot of the first still taken.
func (r *catchRun) run(ctx context.Context, lim *CatchUpLimiter, done chan<- error) {
	var res error
	func() {
		defer func() {
			if p := recover(); p != nil { // a panic leaves the lease released and the back-off started
				_, _ = r.d.finishRound(ctx, r.k, r.token, &r.st, outFailed, 0)
				res = panicked{p}
			}
		}()
		res = r.rounds(ctx)
	}()
	if !r.state.CompareAndSwap(runRunning, runDone) {
		lim.removeOrphan(r.orphanID.Load())
	}
	lim.release()
	done <- res
}
