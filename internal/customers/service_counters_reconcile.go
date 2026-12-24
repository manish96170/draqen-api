package customers

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/jobs"
)

// ReconcileJob is customer.counters_reconcile (nightly, RULE-70): every live customer of the workspace in keyset batches of ReconcileBatchSize ids, EACH
// batch in its own transaction (the platform wall is 25 s). Rows are taken FOR UPDATE SKIP LOCKED (never waited on); locked ids are collected and retried
// in a verified second pass in the same run; if some stay locked the run returns ErrReconcileRetryLater (the queue's bounded retries and dead letter apply;
// the deferral without an attempt is QD-12, lane A). Idempotent, no events, no version bump, no persisted cursor: a crash reruns from the start.
type ReconcileJob struct {
	DB    db.DB
	Batch int // 0 is ReconcileBatchSize
	// Report receives the number of customers whose counters were repaired in committed batches. Optional.
	Report func(repaired int)
	// BeforeRetry is a test seam called before each retry pass over the rows that were locked.
	BeforeRetry func(pass int)
}

// Register adds the handler to a registry (the platform registers it at start-up: lane A).
func (j ReconcileJob) Register(r jobs.Registry) { r.Register(ReconcileKind, j.Run) }

func (j ReconcileJob) Run(ctx context.Context, run jobs.Run) error {
	ws := run.Workspace
	if ws == uuid.Nil || j.DB == nil {
		return ErrBadCounters
	}
	size := j.Batch
	if size <= 0 {
		size = ReconcileBatchSize
	}
	repaired, locked := 0, []uuid.UUID(nil)
	defer func() {
		if j.Report != nil {
			j.Report(repaired)
		}
	}()
	for after := uuid.Nil; ; {
		if err := ctx.Err(); err != nil { // a lost claim cancels the context: no further writes
			return err
		}
		var ids, skipped []uuid.UUID
		var n int64
		err := j.DB.WithTx(ctx, db.TxOptions{Workspace: ws}, func(ctx context.Context, tx db.Tx) (err error) {
			if ids, err = uuidsOf(ctx, tx, sqlReconcileNext, ws, after, size); err != nil || len(ids) == 0 {
				return err
			}
			skipped, n, err = lockAndRecompute(ctx, tx, ws, ids)
			return err
		})
		if err != nil {
			return err
		}
		if len(ids) == 0 {
			break
		}
		repaired += int(n)
		locked = append(locked, skipped...)
		after = ids[len(ids)-1]
		if run.Progress != nil {
			run.Progress(repaired, 0)
		}
	}
	var n int
	var err error
	locked, n, err = j.retry(ctx, run, locked, size)
	repaired += n
	if err != nil {
		return err
	}
	if len(locked) > 0 {
		slog.Error("customers: counters_reconcile: customers stayed locked; the job will retry", "workspace_id", ws, "job_kind", ReconcileKind, "unresolved", len(locked), "attempt", run.Attempt)
		return fmt.Errorf("%w (%d customers)", ErrReconcileRetryLater, len(locked))
	}
	return nil
}

// retry is the verified second pass: two rounds over the ids that were locked; it returns the ids still locked and the customers repaired.
func (j ReconcileJob) retry(ctx context.Context, run jobs.Run, locked []uuid.UUID, size int) (left []uuid.UUID, repaired int, err error) {
	for pass := 0; pass < 2 && len(locked) > 0; pass++ {
		if j.BeforeRetry != nil {
			j.BeforeRetry(pass)
		}
		left = nil
		for i := 0; i < len(locked); i += size {
			if err = ctx.Err(); err != nil { // a lost claim cancels the context
				return nil, repaired, err
			}
			chunk := locked[i:min(i+size, len(locked))]
			var skipped []uuid.UUID
			var n int64
			err = j.DB.WithTx(ctx, db.TxOptions{Workspace: run.Workspace}, func(ctx context.Context, tx db.Tx) (err error) {
				skipped, n, err = lockAndRecompute(ctx, tx, run.Workspace, chunk)
				return err
			})
			if err != nil {
				return nil, repaired, err
			}
			repaired += int(n)
			left = append(left, skipped...)
			if run.Progress != nil {
				run.Progress(repaired, 0)
			}
		}
		locked = left
	}
	return locked, repaired, nil
}
