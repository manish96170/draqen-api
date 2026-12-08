package boot

import (
	"context"
	"errors"
	"io"
	"time"

	"github.com/manish96170/draqen-api/internal/platform/events"
	"github.com/manish96170/draqen-api/internal/platform/obs"
)

const (
	// CatchUpEvery paces CatchUpDue (B50-19: about every ten seconds); CatchUpBatch is its stream limit per call.
	CatchUpEvery = 10 * time.Second
	CatchUpBatch = 50
	signalBuffer = 64
)

// CatchUpper is the part of events.Dispatcher the loop calls.
type CatchUpper interface {
	CatchUp(context.Context, events.CatchUpSignal) (int, error)
	CatchUpDue(context.Context, int) (int, error)
	CatchUpHealth() events.CatchUpHealth
}

// CatchUp is the loop of the events catch-up of one worker. Dispatcher.OnCatchUp feeds Signal, a bounded queue drained by Run in this one
// goroutine, so a delivery never waits for a pass and passes never pile up; CatchUpDue runs on a bounded ticker beside it. Every pass takes a slot
// of the one CatchUpLimiter the dispatchers of the pool share, so the loop cannot hold more connections than that limiter allows.
type CatchUp struct {
	d     CatchUpper
	every time.Duration
	sig   chan events.CatchUpSignal
	out   io.Writer
	m     obs.Metrics
	limit int
}

// NewCatchUp builds a loop over d; every <= 0 means CatchUpEvery. EventsWiring is the only production caller.
func NewCatchUp(d CatchUpper, every time.Duration, out io.Writer, m obs.Metrics) *CatchUp {
	if every <= 0 {
		every = CatchUpEvery
	}
	return &CatchUp{d: d, every: every, limit: CatchUpBatch, sig: make(chan events.CatchUpSignal, signalBuffer), out: out, m: m}
}

// Signal is DispatcherConfig.OnCatchUp. A full queue drops the signal and counts it: the stream stays discoverable through its durable state and
// the next delivery that finds the gap signals again.
func (c *CatchUp) Signal(ctx context.Context, s events.CatchUpSignal) {
	select {
	case c.sig <- s:
	default:
		if c.m != nil {
			c.m.Count(ctx, "consumer_catchup_signal_dropped_total", 1, obs.Dim{Key: "queue", Value: s.Queue})
		}
	}
}

// Run serves signals and the ticker until ctx ends (SIGTERM) and returns nil then; it returns only after the pass in progress, which is bounded by the
// dispatcher's own timeouts, has ended.
func (c *CatchUp) Run(ctx context.Context) error {
	t := time.NewTicker(c.every)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case s := <-c.sig:
			c.report(ctx, "catch-up pass failed", c.one(ctx, s))
		case <-t.C:
			c.tick(ctx)
		}
	}
}

func (c *CatchUp) one(ctx context.Context, s events.CatchUpSignal) error {
	_, err := c.d.CatchUp(ctx, s)
	return err
}

func (c *CatchUp) tick(ctx context.Context) {
	_, err := c.d.CatchUpDue(ctx, c.limit)
	c.report(ctx, "catch-up due run failed", err)
	if h := c.d.CatchUpHealth(); h.Leaked > 0 {
		if c.m != nil {
			c.m.Count(ctx, "consumer_catchup_leaked_slots", float64(h.Leaked))
		}
		Report(c.out, "catch-up: a pass is stuck inside a handler that ignores its context; restart this worker",
			&SafeError{Class: "catchup-leaked", Msg: "events: catch-up slots are leaked; alert on consumer_catchup_orphans_leaked_total and restart"})
	}
}

// report logs a failed pass. A busy limiter and a stop by shutdown are expected and stay quiet: the work stays due.
func (c *CatchUp) report(ctx context.Context, msg string, err error) {
	if err == nil || ctx.Err() != nil || errors.Is(err, events.ErrCatchUpBusy) {
		return
	}
	Report(c.out, "catch-up: "+msg, &SafeError{Class: "catchup", Msg: "events: " + msg, Cause: err})
}
