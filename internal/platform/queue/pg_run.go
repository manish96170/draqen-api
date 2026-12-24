package queue

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
)

func noRows(err error) bool { return errors.Is(err, pgx.ErrNoRows) }

// Subscribe blocks until ctx is done, running SubOpts.Concurrency claim loops (default 1) and, unless disabled, the reaper. A claim or
// load error is counted and logged by class and then retried after the idle back-off: it is never treated as an empty queue and nothing
// is delivered on its basis. It first runs the activation gate (admit) and returns its error without claiming anything; otherwise it returns nil on cancellation.
func (p *PG) Subscribe(ctx context.Context, queue string, h Handler, o SubOpts) error {
	if queue == "" || h == nil {
		return fmt.Errorf("%w: queue and handler are required", ErrBadMessage)
	}
	if err := p.admit(ctx); err != nil {
		return err
	}
	var wg sync.WaitGroup
	for i := 0; i < max(1, o.Concurrency); i++ {
		wg.Add(1)
		go func() { defer wg.Done(); p.loop(ctx, queue, h) }()
	}
	if p.cfg.ReapEvery > 0 {
		wg.Add(1)
		go func() { defer wg.Done(); p.reapLoop(ctx) }()
	}
	wg.Wait()
	return nil
}

func (p *PG) sleep(ctx context.Context, d time.Duration) {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
	case <-t.C:
	}
}

func (p *PG) loop(ctx context.Context, queue string, h Handler) {
	for ctx.Err() == nil {
		c, ok, err := p.claimOne(ctx, queue)
		if err != nil || !ok {
			if err != nil && ctx.Err() == nil {
				p.count(ctx, "queue_claim_errors_total", queue)
				slog.WarnContext(ctx, "queue: claim failed", "queue", queue, "err_type", fmt.Sprintf("%T", err))
			}
			p.sleep(ctx, p.opts.IdleBackoff)
			continue
		}
		if !p.deliver(ctx, queue, c, h) {
			p.sleep(ctx, p.opts.IdleBackoff)
		}
	}
}

// deliver reports false when the row could not be loaded and was handed back or charged; the loop then backs off.
func (p *PG) deliver(ctx context.Context, queue string, c claim, h Handler) bool {
	now := p.clk.Now().UTC()
	d := Delivery{ID: c.id.String(), Attempt: c.attempts, ReceivedAt: now}
	d.Queue, d.Kind, d.WorkspaceID, d.GroupKey, d.DedupeKey, d.Meta = queue, c.kind, c.ws, c.group, c.dedupe, c.trace
	payload, err := p.load(ctx, d, c, now)
	if err != nil {
		p.count(ctx, "queue_claim_errors_total", queue)
		p.loadFailed(ctx, d, c, err)
		return false
	}
	d.Payload = payload
	d.Ack, d.Nack, d.Extend = p.acker(ctx, d, c)
	p.count(ctx, "queue_claimed_total", queue)
	herr := p.run(ctx, h, d)
	switch {
	case herr == nil:
		_ = d.Ack()
	case IsPermanent(herr):
		_ = p.finish(ctx, d, c, "dead", 0, fmt.Sprintf("%T", herr))
	default:
		if until, ok := DeferredUntil(herr); ok {
			_, _ = p.deferState(ctx, d, c, until, Backoff(c.backoff, c.attempts))
			return true
		}
		_ = p.finish(ctx, d, c, "nack", Backoff(c.backoff, c.attempts), fmt.Sprintf("%T", herr))
	}
	return true
}

func (p *PG) run(ctx context.Context, h Handler, d Delivery) (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("queue: handler panicked (%T)", r)
		}
	}()
	return h(ctx, d)
}
