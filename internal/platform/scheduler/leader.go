package scheduler

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

// Leader election and idempotency by due time, in one system transaction (pooler-safe: no session advisory lock, nothing outlives the
// transaction, a dead connection releases it):
//  1. pg_try_advisory_xact_lock on the tick name: one instance runs a tick; the others skip.
//  2. a ledger row in daily_job_runs (job "name@slot", nil workspace): a slot that already ran is skipped, also by a later leader.
//  3. the tick runs while the transaction is open; an error or panic rolls the ledger row back, so the slot can be retried.
//
// The tick's own work uses its own transactions; the system pool needs at least two connections.
const (
	lockSQL   = `SELECT pg_try_advisory_xact_lock(hashtextextended($1, 0))`
	ledgerSQL = `INSERT INTO daily_job_runs (job, day, workspace_id) VALUES ($1, $2::date, '00000000-0000-0000-0000-000000000000') ON CONFLICT DO NOTHING`
	txSlack   = 5 * time.Second
)

var leadFn = lead

func ledgerKey(t Tick, slot time.Time) string {
	return fmt.Sprintf("%s@%s", t.Name, slot.UTC().Format(time.RFC3339))
}

// lead reports whether this instance ran the tick for the slot.
func lead(ctx context.Context, q db.DB, t Tick, slot time.Time) (ran bool, err error) {
	ctx, cancel := context.WithTimeout(ctx, TickTimeout)
	defer cancel()
	opts := db.TxOptions{System: true, Timeout: TickTimeout + txSlack}
	err = q.WithTx(ctx, opts, func(txctx context.Context, tx db.Tx) (ferr error) {
		ran = false
		var leader bool
		if err := rowSQL(txctx, tx, lockSQL, "draqen.scheduler."+t.Name).Scan(&leader); err != nil || !leader {
			return err
		}
		n, err := execSQL(txctx, tx, ledgerSQL, ledgerKey(t, slot), slot.UTC().Format(time.DateOnly))
		if err != nil || n == 0 {
			return err
		}
		defer func() {
			if r := recover(); r != nil {
				ferr = fmt.Errorf("scheduler: tick %s panicked (%T)", t.Name, r)
			}
		}()
		if ferr = t.Run(ctx, slot); ferr == nil {
			ran = true
		}
		return ferr
	})
	if err != nil {
		ran = false
	}
	return ran, err
}

func rowSQL(ctx context.Context, q db.Querier, sql string, args ...any) pgx.Row {
	b := &pgx.Batch{}
	b.Queue(sql, args...)
	return batchRow{q.SendBatch(ctx, b)}
}

type batchRow struct{ br pgx.BatchResults }

func (r batchRow) Scan(dest ...any) error {
	defer r.br.Close()
	return r.br.QueryRow().Scan(dest...)
}

func execSQL(ctx context.Context, q db.Querier, sql string, args ...any) (int64, error) {
	b := &pgx.Batch{}
	b.Queue(sql, args...)
	br := q.SendBatch(ctx, b)
	defer br.Close()
	tag, err := br.Exec()
	return tag.RowsAffected(), err
}
