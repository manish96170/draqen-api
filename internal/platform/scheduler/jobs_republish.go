package scheduler

import (
	"context"
	"log/slog"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

// The age test and the mark use the database clock, not the process clock. FOR UPDATE SKIP LOCKED keeps two sweeps apart. The batch takes
// at most jobsPerWS oldest rows of each workspace per round and orders by that rank first, so one tenant's backlog cannot starve the others;
// $3 holds the jobs that failed in this run so a poison row is not offered again.
const (
	pendingSQL = `SELECT id, workspace_id, queue, kind, coalesce(group_key, '') FROM jobs WHERE id IN (
  SELECT id FROM (SELECT id, created_at, row_number() OVER (PARTITION BY workspace_id ORDER BY created_at, id) AS rn FROM jobs
    WHERE state = 'queued' AND dispatched_at IS NULL AND created_at < now() - $2::interval AND NOT (id = ANY($3))) r
  WHERE rn <= $4 ORDER BY rn, created_at, id LIMIT $1)
  ORDER BY created_at, id FOR UPDATE SKIP LOCKED`
	markSQL = `UPDATE jobs SET dispatched_at = now() WHERE id = ANY($1) AND dispatched_at IS NULL`
)

// republish sends at most jobsLoops*jobsBatch rows per run, in the caller's transaction, so the marks commit with the ledger row. A failing
// job is skipped and not retried in this run; jobsFailMax consecutive failures stop the run. It returns an error only when nothing was
// sent (the transaction then rolls back); otherwise the failures are logged and retried by the next run.
func republish(ctx context.Context, tx db.Tx, send Dispatcher) error {
	var failed []uuid.UUID
	var first error
	sent, streak := 0, 0
	for range jobsLoops {
		jobs, err := pending(ctx, tx, failed)
		if err != nil {
			return err
		}
		ids := make([]uuid.UUID, 0, len(jobs))
		for _, j := range jobs {
			if err := send(ctx, j); err != nil {
				failed, first, streak = append(failed, j.ID), cmpFirst(first, err), streak+1
				if streak >= jobsFailMax {
					break
				}
				continue
			}
			streak = 0
			ids = append(ids, j.ID)
		}
		sent += len(ids)
		if len(ids) > 0 {
			if _, err := execSQL(ctx, tx, markSQL, ids); err != nil {
				return err
			}
		}
		if streak >= jobsFailMax || len(jobs) == 0 || ctx.Err() != nil {
			break
		}
	}
	if first != nil && sent == 0 {
		return first
	}
	if first != nil {
		slog.WarnContext(ctx, "scheduler: tick-jobs skipped failing jobs", "failed", len(failed), "sent", sent)
	}
	return nil
}

func cmpFirst(first, err error) error {
	if first == nil {
		return err
	}
	return first
}

func pending(ctx context.Context, tx db.Tx, skip []uuid.UUID) ([]PendingJob, error) {
	if skip == nil {
		skip = []uuid.UUID{}
	}
	b := &pgx.Batch{}
	b.Queue(pendingSQL, jobsBatch, jobsMinAge, skip, jobsPerWS)
	br := tx.SendBatch(ctx, b)
	defer br.Close()
	rows, err := br.Query()
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var jobs []PendingJob
	for rows.Next() {
		var j PendingJob
		var ws *uuid.UUID
		if err := rows.Scan(&j.ID, &ws, &j.Queue, &j.Kind, &j.GroupKey); err != nil {
			return nil, err
		}
		if ws != nil {
			j.Workspace = *ws
		}
		jobs = append(jobs, j)
	}
	return jobs, rows.Err()
}
