package scheduler

import (
	"context"
	"log/slog"
	"sort"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

// The age test and the mark use the database clock, not the process clock. FOR UPDATE SKIP LOCKED keeps two sweeps apart. The candidates are
// the oldest jobsScan rows (an index scan on ix_jobs_republish, so the work is bounded whatever the backlog); $3 holds the jobs that failed
// in this run and $4 the workspaces whose failure streak tripped the breaker, so neither is offered again.
const (
	pendingSQL = `SELECT id, workspace_id, queue, kind, coalesce(group_key, '') FROM jobs WHERE id IN (
  SELECT id FROM (SELECT id, created_at, row_number() OVER (PARTITION BY workspace_id ORDER BY created_at, id) AS rn FROM (
    SELECT id, workspace_id, created_at FROM jobs WHERE state = 'queued' AND dispatched_at IS NULL AND run_at <= now() AND created_at < now() - $2::interval
      AND NOT (id = ANY($3)) AND coalesce(workspace_id, '00000000-0000-0000-0000-000000000000'::uuid) <> ALL($4) ORDER BY created_at, id LIMIT $5) c) r
  ORDER BY rn, created_at, id LIMIT $1)
  ORDER BY created_at, id FOR UPDATE SKIP LOCKED`
	markSQL = `UPDATE jobs SET dispatched_at = now() WHERE id = ANY($1) AND dispatched_at IS NULL`
)

// republish sends at most jobsLoops*jobsBatch rows per run, in the caller's transaction, so the marks commit with the ledger row. Each
// round visits the workspaces round-robin, so one tenant's backlog cannot starve another. Before every send it checks the leader
// transaction is alive (Fence); the send itself is at-least-once. A failing job is skipped for the run; jobsFailMax consecutive failures of
// one workspace stop that workspace only. It returns an error only when nothing was sent (the transaction then rolls back); otherwise the
// failures are logged and retried by the next run.
func republish(ctx context.Context, tx db.Tx, send Dispatcher) error {
	var failed []uuid.UUID
	tripped := []uuid.UUID{}
	streak := map[uuid.UUID]int{}
	var first error
	sent := 0
	for range jobsLoops {
		jobs, err := pending(ctx, tx, failed, tripped)
		if err != nil {
			return err
		}
		if len(jobs) == 0 || ctx.Err() != nil {
			break
		}
		ids := make([]uuid.UUID, 0, len(jobs))
		for _, j := range roundRobin(jobs) {
			if streak[j.Workspace] >= jobsFailMax {
				continue
			}
			if err := Fence(ctx); err != nil {
				return err
			}
			if err := send(ctx, j); err != nil {
				failed, first = append(failed, j.ID), cmpFirst(first, err)
				if streak[j.Workspace]++; streak[j.Workspace] >= jobsFailMax {
					tripped = append(tripped, j.Workspace)
				}
				continue
			}
			streak[j.Workspace] = 0
			ids = append(ids, j.ID)
		}
		sent += len(ids)
		if len(ids) > 0 {
			if _, err := execSQL(ctx, tx, markSQL, ids); err != nil {
				return err
			}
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

// roundRobin orders jobs (already oldest first) as the first of each workspace, then the second of each, and so on.
func roundRobin(jobs []PendingJob) []PendingJob {
	rank := make(map[uuid.UUID]int, 8)
	rk := make([]int, len(jobs))
	for i, j := range jobs {
		rk[i] = rank[j.Workspace]
		rank[j.Workspace]++
	}
	idx := make([]int, len(jobs))
	for i := range idx {
		idx[i] = i
	}
	sort.SliceStable(idx, func(a, b int) bool { return rk[idx[a]] < rk[idx[b]] })
	out := make([]PendingJob, len(jobs))
	for i, k := range idx {
		out[i] = jobs[k]
	}
	return out
}

func cmpFirst(first, err error) error {
	if first == nil {
		return err
	}
	return first
}

func pending(ctx context.Context, tx db.Tx, skip, tripped []uuid.UUID) ([]PendingJob, error) {
	if skip == nil {
		skip = []uuid.UUID{}
	}
	b := &pgx.Batch{}
	b.Queue(pendingSQL, jobsBatch, jobsMinAge, skip, tripped, jobsScan)
	br := tx.SendBatch(ctx, b)
	defer func() { _ = br.Close() }()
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
