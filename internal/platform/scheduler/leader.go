package scheduler

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

// Leader election, fencing and idempotency by due time, in ONE system transaction (pooler-safe: no session advisory lock):
//  1. pg_try_advisory_xact_lock on the tick name: one instance runs a tick; the others skip.
//  2. a ledger row in daily_job_runs (job "name@slot", nil workspace, primary key = the unique (slot, job) constraint): a slot that already
//     ran is skipped, also by a later leader.
//  3. the tick runs with that transaction in its context (TxFrom). Its database effects are in the same transaction as the marker: they
//     commit with it or not at all, and a leader that lost the lock (dead connection) is fenced because its transaction can never commit.
//
// An effect outside the transaction (SQS, the relay's own connections) is not fenced: it is at-least-once and its consumer must dedupe.
const (
	lockSQL   = `SELECT pg_try_advisory_xact_lock(hashtextextended($1, 0))`
	ledgerSQL = `INSERT INTO daily_job_runs (job, day, workspace_id) VALUES ($1, $2::date, '00000000-0000-0000-0000-000000000000') ON CONFLICT DO NOTHING`
	txSlack   = 5 * time.Second
)

type txKey struct{}

// TxFrom returns the leader transaction a running tick must use for its database effects.
func TxFrom(ctx context.Context) (db.Tx, bool) {
	tx, ok := ctx.Value(txKey{}).(db.Tx)
	return tx, ok
}

// Fence fails when the leader transaction is gone (the lock connection died: a stale leader). A tick calls it immediately before an effect
// outside the transaction (SQS, a relay call): it narrows the window of a stale send to the call in flight, it cannot close it, so such
// effects stay at-least-once and their consumers dedupe (06b:183: by jobs.id).
func Fence(ctx context.Context) error {
	tx, ok := TxFrom(ctx)
	if !ok {
		return ErrNoTx
	}
	_, err := execSQL(ctx, tx, `SELECT 1`)
	return err
}

func ledgerKey(t Tick, slot time.Time) string {
	return fmt.Sprintf("%s@%s", t.Name, slot.UTC().Format(time.RFC3339))
}

func (s *Scheduler) leadSlot(ctx context.Context, t Tick, slot time.Time) (ran bool, err error) {
	ctx, cancel := context.WithTimeout(ctx, TickTimeout) // the budget includes the wait for leader capacity
	defer cancel()
	select {
	case s.slots <- struct{}{}:
		defer func() { <-s.slots }()
	case <-ctx.Done():
		return false, fmt.Errorf("%w: %w", ErrBusy, ctx.Err())
	}
	opts := db.TxOptions{System: true, Timeout: TickTimeout + txSlack}
	err = s.q.WithTx(ctx, opts, func(txctx context.Context, tx db.Tx) error {
		ran = false
		var leader bool
		if err := rowSQL(txctx, tx, lockSQL, "draqen.scheduler."+t.Name).Scan(&leader); err != nil {
			return err
		}
		if !leader {
			return ErrLeaderBusy
		}
		n, err := execSQL(txctx, tx, ledgerSQL, ledgerKey(t, slot), slot.UTC().Format(time.DateOnly))
		if err != nil || n == 0 {
			return err
		}
		if err := s.runBounded(context.WithValue(txctx, txKey{}, tx), t, slot); err != nil {
			return err
		}
		ran = true
		return nil
	})
	if err != nil {
		ran = false
	}
	return ran, err
}

// runBounded runs the tick on the leader goroutine (the lock-order lint forbids a goroutine that reaches SQL). The wall budget is the context:
// it cancels the tick's in-flight SQL and the leader transaction, so a tick that does its work through TxFrom is bounded, and a tick that
// returns after the deadline never commits (nil is turned into an error). A tick must honour ctx; one that blocks outside ctx is not
// preemptible in Go (owner decision recorded in the PR).
func (s *Scheduler) runBounded(ctx context.Context, t Tick, slot time.Time) (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("scheduler: tick %s panicked (%T)", t.Name, r)
		}
	}()
	if err = t.Run(ctx, slot); err == nil && ctx.Err() != nil {
		err = fmt.Errorf("%w: %s", ErrTickTimeout, t.Name)
	}
	return err
}

func rowSQL(ctx context.Context, q db.Querier, sql string, args ...any) pgx.Row {
	b := &pgx.Batch{}
	b.Queue(sql, args...)
	return batchRow{q.SendBatch(ctx, b)}
}

type batchRow struct{ br pgx.BatchResults }

func (r batchRow) Scan(dest ...any) error {
	defer func() { _ = r.br.Close() }()
	return r.br.QueryRow().Scan(dest...)
}

func execSQL(ctx context.Context, q db.Querier, sql string, args ...any) (int64, error) {
	b := &pgx.Batch{}
	b.Queue(sql, args...)
	br := q.SendBatch(ctx, b)
	defer func() { _ = br.Close() }()
	tag, err := br.Exec()
	return tag.RowsAffected(), err
}
