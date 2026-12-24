package customers

import (
	"context"
	"encoding/json"
	"log/slog"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/events"
	"github.com/manish96170/draqen-api/internal/platform/jobs"
)

// DemandReconcileJob is customer.demand_reconcile (F14 8.5), the follow-up that F14-U-10 (fx_change, arr_change with customer_id) and F14-U-12 enqueue.
// Keyset pages of DemandBatchSize issue ids over the issues WITH links or nonzero demand (only the issues linked to customer_id for an arr_change), ONE
// transaction per page. LOCK ORDER: the job takes the issue_support rows only (ascending id, FOR UPDATE SKIP LOCKED, never waiting): writers go issue ->
// request -> support, so it cannot close a cycle. That ONE lock statement decides the state: locked ids are rolled up in a LATER statement, the rest are
// retried in DemandRetryPasses passes, then ErrDemandRetryLater. Issues the role cannot see (restricted, hidden by RLS: QD-14, lane A) are skipped and
// REPORTED, never zeroed from an incomplete scan. The claim is renewed (Progress) and ctx.Err() is checked per page AND per retry chunk. Not registered.
type DemandReconcileJob struct {
	DB       db.DB
	Notifier FXNotifier
	FX       FXSettings
	Batch    int
	// Report receives the committed written rows and the issues skipped as restricted. Optional.
	Report func(written, restricted int)
	// BeforeRetry and AfterPage are test seams (nil in production); AfterPage runs inside a page transaction after the page ids were read.
	BeforeRetry func(pass int)
	// Demand publishes the changed ids of each page (nil: none). Pending receives the issues without an issue_support row (skipped, never created here).
	Demand  DemandPublisher
	Pending func(n int)
	// AfterApply runs inside a page transaction after its writes (an error rolls the page back); AfterCommit runs after a page committed (an error ends the run).
	AfterApply  func() error
	AfterCommit func(page int) error
	AfterPage   func()
}

// DemandPayload is the payload the enqueuers send: {trigger: 'arr_change'|'fx_change'|..., customer_id?, fx_version?}.
type DemandPayload struct {
	Trigger    string    `json:"trigger"`
	CustomerID uuid.UUID `json:"customer_id"`
	FXVersion  string    `json:"fx_version"`
}

func (j DemandReconcileJob) Register(r jobs.Registry) { r.Register(DemandReconcileKind, j.Run) }

type demandRun struct {
	j                 DemandReconcileJob
	st                PgStore
	ws                uuid.UUID
	p                 DemandPayload
	run               jobs.Run
	written, restrict int
	lostIDs           []uuid.UUID // pending: links but no issue_support row
	pending           int         // of those, still unresolved at the end
}

func (j DemandReconcileJob) Run(ctx context.Context, run jobs.Run) error {
	var p DemandPayload
	if run.Workspace == uuid.Nil || j.DB == nil || len(run.Payload) > 0 && json.Unmarshal(run.Payload, &p) != nil {
		return ErrBadDemand
	}
	if p.Trigger == "" {
		p.Trigger = "manual"
	}
	size := j.Batch
	if size <= 0 || size > DemandBatchSize {
		size = DemandBatchSize
	}
	d := &demandRun{j: j, ws: run.Workspace, p: p, run: run}
	defer func() {
		if j.Report != nil {
			j.Report(d.written, d.restrict)
		}
		if j.Pending != nil {
			j.Pending(d.pending)
		}
	}()
	locked, err := d.pages(ctx, size)
	if err != nil {
		return err
	}
	if locked, err = d.retry(ctx, locked, size); err != nil {
		return err
	}
	if err = d.heal(ctx, size, &locked); err != nil {
		return err
	}
	if len(locked) > 0 || d.pending > 0 {
		slog.Error("customers: demand_reconcile: issues stayed locked or have no support row; the job will retry", "workspace_id", d.ws, "locked", len(locked), "pending", d.pending, "attempt", run.Attempt)
		return ErrDemandRetryLater
	}
	return d.finish(ctx)
}

func (d *demandRun) pages(ctx context.Context, size int) (locked []uuid.UUID, err error) {
	pageNo := 0
	for after := uuid.Nil; ; {
		if err = ctx.Err(); err != nil {
			return nil, err
		}
		ids, out, err := d.page(ctx, nil, func(ctx context.Context, tx db.Tx) (ids []uuid.UUID, err error) {
			if d.p.CustomerID != uuid.Nil && d.p.Trigger == "arr_change" {
				ids, err = uuidsOf(ctx, tx, sqlDemandNextCust, d.ws, after, size, d.p.CustomerID)
			} else {
				ids, err = uuidsOf(ctx, tx, sqlDemandNext, d.ws, after, size)
			}
			if err == nil && len(ids) > 0 && d.j.AfterPage != nil {
				d.j.AfterPage()
			}
			return ids, err
		})
		if err != nil || len(ids) == 0 {
			return locked, err
		}
		locked = append(locked, out.skipped...)
		after = ids[len(ids)-1]
		d.progress()
		pageNo++
		if d.j.AfterCommit != nil {
			if err = d.j.AfterCommit(pageNo); err != nil {
				return locked, err
			}
		}
	}
}

func (d *demandRun) progress() {
	if d.run.Progress != nil {
		d.run.Progress(d.written, 0)
	}
}

func (d *demandRun) retry(ctx context.Context, locked []uuid.UUID, size int) ([]uuid.UUID, error) {
	for pass := 0; pass < DemandRetryPasses && len(locked) > 0; pass++ {
		if d.j.BeforeRetry != nil {
			d.j.BeforeRetry(pass)
		}
		var left []uuid.UUID
		for i := 0; i < len(locked); i += size {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			chunk := locked[i:min(i+size, len(locked))]
			_, out, err := d.page(ctx, chunk, nil)
			if err != nil {
				return nil, err
			}
			left = append(left, out.skipped...)
			d.progress()
		}
		locked = left
	}
	return locked, nil
}

func (d *demandRun) considered() int {
	if d.p.CustomerID != uuid.Nil {
		return 1
	}
	return 0
}

// finish stages customer_demand.recomputed ONCE, at the end of a COMPLETED run, with the run's committed totals (key demand:{job_id}). A run that stopped early
// (a crash, a lost claim, retry-later) stages none; the retry recounts only what IT writes (rows repaired by an earlier attempt are not recounted: documented).
func (d *demandRun) finish(ctx context.Context) error {
	if d.written == 0 {
		return nil
	}
	return d.j.DB.WithTx(ctx, db.TxOptions{Workspace: d.ws}, func(ctx context.Context, tx db.Tx) error {
		return events.From(tx).Emit(ctx, EventDemandRecomputed(d.run.ID, d.written, d.considered(), d.p.Trigger, d.p.FXVersion))
	})
}
