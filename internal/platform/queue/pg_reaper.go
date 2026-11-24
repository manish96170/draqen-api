package queue

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

// reapSQL re-queues running rows whose lease expired; a row that already used max_attempts becomes dead. The state change is what fences
// the old owner: its token no longer matches a running row. The attempt a crash used stays counted (state lives in the row).
const reapSQL = `UPDATE jobs SET state = CASE WHEN attempts >= max_attempts THEN 'dead' ELSE 'queued' END,
  run_at = CASE WHEN attempts >= max_attempts THEN run_at ELSE $1::timestamptz END,
  finished_at = CASE WHEN attempts >= max_attempts THEN $1::timestamptz ELSE NULL END, last_error = 'lease_expired',
  locked_by = NULL, locked_until = NULL
WHERE state = 'running' AND locked_until < $1
RETURNING id, queue, kind, workspace_id, attempts, max_attempts, state, chain_id, chain_depth, request_id, requested_by_id`

// Reap re-queues expired claims and returns how many rows it moved. A database error is returned, never counted as zero.
func (p *PG) Reap(ctx context.Context) (int, error) {
	now := p.clk.Now().UTC()
	var lives []Life
	err := p.db.WithTx(ctx, p.system(), func(ctx context.Context, tx db.Tx) error {
		lives = lives[:0]
		b := &pgx.Batch{}
		b.Queue(reapSQL, now)
		br := tx.SendBatch(ctx, b)
		defer br.Close()
		rows, err := br.Query()
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var (
				l          Life
				ws, ch, by *uuid.UUID
				state      string
				depth      *int16
				rid        *string
			)
			if err := rows.Scan(&l.ID, &l.Queue, &l.Kind, &ws, &l.Attempt, &l.MaxAttempts, &state, &ch, &depth, &rid, &by); err != nil {
				return err
			}
			l.Workspace, l.Err, l.Event = deref(ws), "lease_expired", map[string]string{"dead": "dead", "queued": "failed"}[state]
			l.Meta = Trace{RequestID: derefS(rid), ChainID: deref(ch), RequestedBy: deref(by)}
			if depth != nil {
				l.Meta.ChainDepth = int(*depth)
			}
			lives = append(lives, l)
		}
		return rows.Err()
	})
	if err != nil {
		return 0, fmt.Errorf("queue: reap: %w", err)
	}
	for _, l := range lives {
		p.count(ctx, "queue_reaped_total", l.Queue)
		if l.Event == "dead" {
			p.count(ctx, "job_dead_total", l.Queue)
		}
		if p.cfg.OnLife != nil {
			_ = safeLife(ctx, p.cfg.OnLife, l)
		}
	}
	return len(lives), nil
}

func (p *PG) reapLoop(ctx context.Context) {
	for ctx.Err() == nil {
		p.sleep(ctx, p.cfg.ReapEvery)
		if ctx.Err() != nil {
			return
		}
		if _, err := p.Reap(ctx); err != nil {
			slog.WarnContext(ctx, "queue: reaper failed", "err_type", fmt.Sprintf("%T", err))
		}
	}
}
