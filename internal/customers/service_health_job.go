package customers

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/jobs"
)

// HealthJob is customer.health_recompute (RULE-30..34). Payload {mode: workspace|customer|clear, customer_id?, config_version, trigger}; an empty mode is
// workspace (the F14-U-10 follow-ups queue {trigger, fx_version, customer_id?}: a customer_id means customer mode). The workspace is the one of the job
// row. Work is keyset batches of HealthBatchSize ids, ONE transaction each (platform wall 25 s), the four signal queries as GROUP BY per batch and set-based
// writes. LOCK ORDER (service_tier_lock.go): every batch takes the health config lock SHARED first, re-reads the configuration (a job of an older config
// version, or one that finds health disabled, writes nothing), then the customer rows ascending with FOR UPDATE SKIP LOCKED: locked ids are collected and
// retried in HealthRetryPasses passes, then ErrHealthRetryLater (queue retries; QD-12 is lane A). It bumps no customer version; the touch trigger moves
// updated_at (accepted). A source error fails the batch: it is never counted as a missing signal.
type HealthJob struct {
	DB       db.DB
	Notifier HealthNotifier // optional: the owner's system_notice (fake only until lane A)
	Batch    int
	// Report receives (customers written, crossings) of committed batches. Optional.
	Report func(written, crossed int)
	// BeforeRetry is a test seam called before each retry pass.
	BeforeRetry func(pass int)
	// AfterConfigLock is a test seam called inside a batch transaction right after the shared config lock is taken (nil in production).
	AfterConfigLock func()
	// AfterApply is a test seam called after a batch applied its writes and before the commit; an error rolls the batch back (nil in production).
	AfterApply func() error
	// AfterPage is a test seam called inside a page transaction after the page ids were read and before the rows are locked (nil in production).
	AfterPage func()
}

// Register adds the handler to a registry (lane A registers it at start-up).
func (j HealthJob) Register(r jobs.Registry) { r.Register(HealthRecomputeKind, j.Run) }

type batchOut struct {
	skipped          []uuid.UUID
	written, crossed int
	stale            bool
}

func (j HealthJob) Run(ctx context.Context, run jobs.Run) error {
	var p HealthPayload
	if run.Workspace == uuid.Nil || j.DB == nil || len(run.Payload) > 0 && json.Unmarshal(run.Payload, &p) != nil {
		return ErrBadHealth
	}
	if p.Mode == "" && p.CustomerID != uuid.Nil {
		p.Mode = HealthModeCustomer
	}
	size := j.Batch
	if size <= 0 || size > HealthBatchSize {
		size = HealthBatchSize
	}
	var locked []uuid.UUID
	var err error
	w, x := 0, 0
	defer func() {
		if j.Report != nil {
			j.Report(w, x)
		}
	}()
	step := func(ids []uuid.UUID) (batchOut, error) {
		var o batchOut
		err := j.DB.WithTx(ctx, db.TxOptions{Workspace: run.Workspace}, func(ctx context.Context, tx db.Tx) (err error) {
			o, err = j.batch(ctx, tx, run.Workspace, p, ids)
			return err
		})
		if err != nil {
			return batchOut{}, err
		}
		w, x = w+o.written, x+o.crossed
		return o, nil
	}
	if p.Mode == HealthModeCustomer {
		if p.CustomerID == uuid.Nil {
			return ErrBadHealth
		}
		var o batchOut
		o, err = step([]uuid.UUID{p.CustomerID})
		locked = o.skipped
		if err != nil || o.stale {
			return err
		}
	} else {
		var stale bool
		var o batchOut
		locked, o, stale, err = j.pages(ctx, run, p, size)
		w, x = w+o.written, x+o.crossed
		if err != nil || stale {
			return err
		}
	}
	return j.retry(ctx, run, step, locked, size)
}

func (j HealthJob) retry(ctx context.Context, run jobs.Run, step func([]uuid.UUID) (batchOut, error), locked []uuid.UUID, size int) error {
	for pass := 0; pass < HealthRetryPasses && len(locked) > 0; pass++ {
		if j.BeforeRetry != nil {
			j.BeforeRetry(pass)
		}
		var left []uuid.UUID
		for i := 0; i < len(locked); i += size {
			if err := ctx.Err(); err != nil {
				return err
			}
			o, err := step(locked[i:min(i+size, len(locked))])
			if err != nil || o.stale {
				return err
			}
			left = append(left, o.skipped...)
			beat(run, 0) // renew per chunk
		}
		locked = left
	}
	if len(locked) > 0 {
		slog.Error("customers: health_recompute: customers stayed locked; the job will retry", "workspace_id", run.Workspace, "job_kind", HealthRecomputeKind, "unresolved", len(locked), "attempt", run.Attempt)
		return fmt.Errorf("%w (%d customers)", ErrHealthRetryLater, len(locked))
	}
	return nil
}

// KEYSET CAVEAT: pages walk the ids in ascending order, so a customer inserted at or behind the current cursor during a run is missed by it; the next
// run (consumer, nightly or a config save) scores it. A customer restored after its page committed is likewise picked up by the next run.
// pages walks the workspace in keyset batches, one transaction each; it returns the ids that were locked, the totals of the COMMITTED batches, and whether
// a batch found the job obsolete. A failed batch contributes nothing.
func (j HealthJob) pages(ctx context.Context, run jobs.Run, p HealthPayload, size int) (locked []uuid.UUID, total batchOut, stale bool, err error) {
	ws := run.Workspace
	for after := uuid.Nil; ; {
		if err = ctx.Err(); err != nil { // a lost claim cancels the context: stop before any further write
			return nil, total, false, err
		}
		var ids []uuid.UUID
		var o batchOut
		err = j.DB.WithTx(ctx, db.TxOptions{Workspace: ws}, func(ctx context.Context, tx db.Tx) (err error) {
			ids, o, err = j.page(ctx, tx, ws, p, after, size)
			return err
		})
		if err != nil {
			return nil, total, false, err
		}
		total.written, total.crossed = total.written+o.written, total.crossed+o.crossed
		if o.stale {
			return nil, total, true, nil
		}
		if len(ids) == 0 {
			return locked, total, false, nil
		}
		locked = append(locked, o.skipped...)
		after = ids[len(ids)-1]
		beat(run, total.written)
	}
}

// beat renews the queue claim (Progress extends the lease; a lost claim cancels the context of the handler).
func beat(run jobs.Run, done int) {
	if run.Progress != nil {
		run.Progress(done, 0)
	} else if run.Heartbeat != nil {
		run.Heartbeat()
	}
}
