package queue

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

func noRows(err error) bool { return errors.Is(err, pgx.ErrNoRows) }

func safeLife(ctx context.Context, f func(context.Context, Life) error, l Life) (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("queue: life hook panicked (%T)", r)
		}
	}()
	return f(ctx, l)
}

// Subscribe blocks until ctx is done, running SubOpts.Concurrency claim loops (default 1) and, unless disabled, the reaper. A claim or
// load error is counted and logged by class and then retried after the idle back-off: it is never treated as an empty queue and nothing
// is delivered on its basis. It returns nil on cancellation.
func (p *PG) Subscribe(ctx context.Context, queue string, h Handler, o SubOpts) error {
	if queue == "" || h == nil {
		return fmt.Errorf("%w: queue and handler are required", ErrBadMessage)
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

// deliver reports false when the row could not be loaded and was released; the loop then backs off.
func (p *PG) deliver(ctx context.Context, queue string, c claim, h Handler) bool {
	now := p.clk.Now().UTC()
	d, ri, err := p.load(ctx, queue, c, now)
	if err != nil {
		p.count(ctx, "queue_claim_errors_total", queue)
		p.release(c, queue)
		return false
	}
	p.count(ctx, "queue_claimed_total", queue)
	p.life(ctx, d, ri, "started", "", now)
	herr := p.run(ctx, h, d)
	switch {
	case herr == nil:
		_ = d.Ack()
	case IsPermanent(herr):
		_ = p.finish(ctx, d, c, ri, "dead", 0, fmt.Sprintf("%T", herr))
	default:
		_ = p.finish(ctx, d, c, ri, "nack", Backoff(ri.backoff, d.Attempt), fmt.Sprintf("%T", herr))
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

// release hands a claim back after a load failure: the attempt it consumed is returned (nothing ran), fenced by the same token.
func (p *PG) release(c claim, queue string) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_ = p.db.WithTx(ctx, p.system(), func(ctx context.Context, tx db.Tx) error {
		_, err := execSQL(ctx, tx, `UPDATE jobs SET state = 'queued', attempts = attempts - 1, locked_by = NULL, locked_until = NULL
		  WHERE id = $1 AND locked_by = $2 AND state = 'running'`, c.id, c.token)
		return err
	})
}
