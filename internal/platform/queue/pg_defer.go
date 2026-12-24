package queue

import (
	"context"
	"time"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

// DefaultMaxDeferAge bounds how long a job may be deferred in total: a defer is refused when the new run time would lie more than this after the job's
// first claim. The row has no deferral counter (that would need a platform migration), so the bound is a deadline on started_at, which both the
// system role and the tenant role can read. A refused defer is settled as an ordinary failure (it consumes the attempt, backs off and ends dead
// when the attempts are used up), so a job that is deferred forever surfaces in the dead-letter queue. PGConfig.MaxDeferAge overrides it.
const DefaultMaxDeferAge = 24 * time.Hour

// MinDefer is the shortest defer: an earlier time is moved to now + MinDefer, so a handler cannot spin on its own job.
const MinDefer = time.Second

// The defer is fenced by the per-claim token like every finishing statement, so a stale worker whose claim was taken over matches no row. It
// hands back the attempt the claim charged and keeps started_at, the first claim of the job, which anchors the age bound: $4 is the bound in seconds.
const deferSQL = `UPDATE jobs SET state = 'queued', attempts = attempts - 1, run_at = $3::timestamptz, dispatched_at = NULL, locked_by = NULL, locked_until = NULL
  WHERE id = $1 AND locked_by = $2 AND state = 'running' AND attempts >= 1 AND started_at IS NOT NULL
    AND $3::timestamptz <= started_at + make_interval(secs => $4::float8)
  RETURNING state`

const heldSQL = `SELECT 1 FROM jobs WHERE id = $1 AND locked_by = $2 AND state = 'running'`

func (p *PG) maxDeferAge() time.Duration {
	if p.cfg.MaxDeferAge > 0 {
		return p.cfg.MaxDeferAge
	}
	return DefaultMaxDeferAge
}

// deferState puts the claimed row back to queued at until without consuming an attempt. It reports the event of the transition: "deferred",
// or, when the age bound refuses the defer, the outcome of the ordinary failure path ("failed" re-queued after nackDelay, or "dead"). A claim
// that is no longer held gives ErrLeaseLost and nothing is written.
func (p *PG) deferState(ctx context.Context, d Delivery, c claim, until time.Time, nackDelay time.Duration) (string, error) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), ioTimeout)
	defer cancel()
	now := p.clk.Now().UTC()
	until = until.UTC()
	if floor := now.Add(MinDefer); until.Before(floor) {
		until = floor
	}
	ctx = p.lifeCtx(ctx, p.lifeOf(d, c, "", "deferred", now))
	var ev string
	err := p.db.WithTx(ctx, p.txFor(c), func(ctx context.Context, tx db.Tx) error {
		var st string
		e := rowSQL(ctx, tx, deferSQL, c.id, c.token, until, p.maxDeferAge().Seconds()).Scan(&st)
		switch {
		case e == nil:
			ev = "deferred"
		case !noRows(e):
			return e
		default:
			var one int
			if h := rowSQL(ctx, tx, heldSQL, c.id, c.token).Scan(&one); h != nil {
				if noRows(h) {
					return ErrLeaseLost
				}
				return h
			}
			state, e := p.transition(ctx, tx, c, "nack", nackDelay, "defer_limit", now)
			if e != nil {
				return e
			}
			ev = map[string]string{"dead": "dead", "queued": "failed"}[state]
		}
		return p.lifeTx(ctx, tx, p.lifeOf(d, c, ev, map[string]string{"deferred": "", "failed": "defer_limit", "dead": "defer_limit"}[ev], now))
	})
	switch {
	case err == ErrLeaseLost:
		p.count(ctx, "queue_lease_lost_total", d.Queue)
	case err != nil:
		p.count(ctx, "queue_life_errors_total", d.Queue)
	case ev == "deferred":
		p.count(ctx, "queue_deferred_total", d.Queue)
	case ev == "dead":
		p.count(ctx, "job_dead_total", d.Queue)
	}
	if err != nil {
		return "", err
	}
	return ev, nil
}
