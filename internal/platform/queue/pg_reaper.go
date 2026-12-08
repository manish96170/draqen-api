package queue

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

// The reaper re-queues running rows whose lease expired; a row that already used max_attempts becomes dead. Finding the rows is the
// narrow system part (lifecycle columns only); the transition of a tenant row is a fenced draqen_app transaction of its workspace that
// also stages the events, exactly like finish. A re-queued row gets dispatched_at = NULL: in SQS mode its message may be gone (acked as a duplicate while
// the crashed claim still held the lease), so the next tick-jobs republishes it; a duplicate message is acked (leased or finished) and harmless. The fence (token, state running, lease expired) is what stops the old owner: its token no
// longer matches. The attempt a crash used stays counted.
const (
	reapScanSQL = `SELECT id, workspace_id, queue, kind, locked_by, attempts, max_attempts, chain_id, chain_depth, request_id, requested_by_id
  FROM jobs WHERE state = 'running' AND locked_until < $1 ORDER BY locked_until LIMIT $2`
	reapSQL = `UPDATE jobs SET state = CASE WHEN attempts >= max_attempts THEN 'dead' ELSE 'queued' END,
  run_at = CASE WHEN attempts >= max_attempts THEN run_at ELSE $1::timestamptz END,
  finished_at = CASE WHEN attempts >= max_attempts THEN $1::timestamptz ELSE NULL END, last_error = 'lease_expired',
  dispatched_at = CASE WHEN attempts >= max_attempts THEN dispatched_at ELSE NULL END, locked_by = NULL, locked_until = NULL
  WHERE id = $2 AND locked_by = $3 AND state = 'running' AND locked_until < $1 RETURNING state`
	reapBatch = 200
)

type expired struct {
	c     claim
	queue string
}

func (p *PG) scanExpired(ctx context.Context, now time.Time) (out []expired, err error) {
	err = p.db.WithTx(ctx, db.TxOptions{System: true, ReadOnly: true, Placement: p.cfg.Placement}, func(ctx context.Context, tx db.Tx) error {
		out = out[:0]
		b := &pgx.Batch{}
		b.Queue(reapScanSQL, now, reapBatch)
		br := tx.SendBatch(ctx, b)
		defer func() { _ = br.Close() }()
		rows, err := br.Query()
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var (
				e          expired
				ws, ch, by *uuid.UUID
				depth      *int16
				rid        *string
			)
			if err := rows.Scan(&e.c.id, &ws, &e.queue, &e.c.kind, &e.c.token, &e.c.attempts, &e.c.max, &ch, &depth, &rid, &by); err != nil {
				return err
			}
			e.c.ws, e.c.trace = deref(ws), Trace{RequestID: derefS(rid), ChainID: deref(ch), RequestedBy: deref(by)}
			if depth != nil {
				e.c.trace.ChainDepth = int(*depth)
			}
			out = append(out, e)
		}
		return rows.Err()
	})
	return out, err
}

func (p *PG) reapOne(ctx context.Context, e expired, now time.Time) (moved bool, err error) {
	var dead bool
	d := Delivery{ReceivedAt: now}
	d.Queue = e.queue
	ctx = p.lifeCtx(ctx, p.lifeOf(d, e.c, "", "lease_expired", now))
	err = p.db.WithTx(ctx, p.txFor(e.c), func(ctx context.Context, tx db.Tx) error {
		var state string
		if err := rowSQL(ctx, tx, reapSQL, now, e.c.id, e.c.token).Scan(&state); err != nil {
			if noRows(err) {
				return nil
			}
			return err
		}
		moved = true
		dead = state == "dead"
		ev := map[string]string{"dead": "dead", "queued": "failed"}[state]
		return p.lifeTx(ctx, tx, p.lifeOf(d, e.c, ev, "lease_expired", now))
	})
	if err == nil && moved {
		p.count(ctx, "queue_reaped_total", e.queue)
		if dead {
			p.count(ctx, "job_dead_total", e.queue)
		}
	}
	return moved && err == nil, err
}

// Reap re-queues expired claims and returns how many rows it moved. A database error is returned, never counted as zero; rows moved before
// the error stay moved (each is its own transaction with its events).
func (p *PG) Reap(ctx context.Context) (int, error) {
	if err := p.admit(ctx); err != nil {
		return 0, err
	}
	n := 0
	for {
		now := p.clk.Now().UTC()
		rows, err := p.scanExpired(ctx, now)
		if err != nil {
			return n, fmt.Errorf("queue: reap: %w", err)
		}
		for _, e := range rows {
			moved, err := p.reapOne(ctx, e, now)
			if err != nil {
				return n, fmt.Errorf("queue: reap: %w", err)
			}
			if moved {
				n++
			}
		}
		if len(rows) < reapBatch {
			return n, nil
		}
	}
}

func (p *PG) reapLoop(ctx context.Context) {
	for ctx.Err() == nil {
		p.sleep(ctx, p.cfg.ReapEvery)
		if ctx.Err() != nil {
			return
		}
		if _, err := p.Reap(ctx); err != nil {
			p.count(ctx, "queue_reap_errors_total", "")
			slog.WarnContext(ctx, "queue: reaper failed", "err_type", fmt.Sprintf("%T", err))
		}
	}
}
