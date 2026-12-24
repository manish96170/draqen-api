package customers

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/jobs"
)

const (
	// RebaseBatchSize is the customers per transaction (RULE-57); the platform transaction wall is 25 s, so each batch commits on its own.
	RebaseBatchSize = 1000
	// Follow-up kinds of RULE-57, queued once the rebase is done (both are seeded in job_kinds).
	DemandReconcileKind = "customer.demand_reconcile"
	HealthRecomputeKind = "customer.health_recompute"
	// FXNoticeWindow is RULE-56: one system_notice per 24 h.
	FXNoticeWindow = 24 * time.Hour
)

// FXNoticeKey is the dedupe key of the missing-rate notice of a workspace: one per workspace and window, whatever the currencies or the table version.
func FXNoticeKey(ws uuid.UUID) string { return "customers.fx_missing:" + ws.String() }

// RebaseJob is customer.arr_rebase (F14 8.4): it converts the ARR of every customer that is not at the current fx_version, in keyset batches of
// RebaseBatchSize, each in its own transaction. It is idempotent (a row at the current version is never read again, so a second run changes nothing) and
// resumable (a retry continues where the failed attempt stopped). A currency without a rate gets arr_base_cents = NULL and the version (RULE-56), so the
// row is not read again either. A rebase is a derived recompute: it emits no customer.* event and does not bump customers.version.
type RebaseJob struct {
	DB       db.DB
	Store    FXStore
	FX       FXSettings
	Notifier FXNotifier
	Enqueue  EnqueueFunc // nil is jobs.EnqueueKind
	Batch    int         // 0 is RebaseBatchSize
	// Report receives the number of customers whose result overflowed bigint (stamped, NULL base) in the batches that COMMITTED. Optional.
	Report func(unconvertible int)
}

// A batch never waits on a customer row (SKIP LOCKED); its only wait is the shared FX lock behind a table save, bounded by the platform lock_timeout of the
// transaction (the module may not set the GUC itself: lane A item).

// ErrRebaseRetryLater: only rows held by other transactions are left; the batches done are committed and the queue runs the job again through its normal
// failure path (bounded attempts, backoff, dead letter): it consumes an attempt. LIMITATION (lane A item): the design wants a fenced queue operation "defer
// without consuming an attempt", valid for PostgreSQL and SQS-pointer execution; it is platform code and does not exist. A row stays unstamped only while
// another transaction holds it for the whole retry window; any later save, edit or manual rerun repairs it (the job is idempotent).
var ErrRebaseRetryLater = errors.New("customers: arr_rebase: rows are locked, retry later")

// NewRebaseJob rejects a nil port.
func NewRebaseJob(j RebaseJob) (*RebaseJob, error) {
	if j.DB == nil || j.Store == nil || j.FX == nil || j.Notifier == nil {
		return nil, ErrBadRebase
	}
	if j.Enqueue == nil {
		j.Enqueue = jobs.EnqueueKind
	}
	if j.Batch <= 0 {
		j.Batch = RebaseBatchSize
	}
	return &j, nil
}

// Register adds the job to the registry of the process (the platform registers it at start-up).
func (j *RebaseJob) Register(r jobs.Registry) { r.Register(RebaseKind, j.Run) }

// Run is the jobs.Func. The workspace is the one of the job row, never of the payload. An edit-mode payload dispatches the targeted follow-ups of one
// customer and scans nothing. A workspace payload names the settings version it was queued for: a batch that finds another one current stops without
// writing and without follow-ups, because the job of the newer save owns both (keep: both the settings and the content version are checked).
func (j *RebaseJob) Run(ctx context.Context, run jobs.Run) error {
	ws := run.Workspace
	if ws == uuid.Nil {
		return ErrBadRebase
	}
	var p RebasePayload
	if len(run.Payload) > 0 {
		if err := json.Unmarshal(run.Payload, &p); err != nil {
			return ErrBadRebase
		}
	}
	if p.Mode == ModeEdit {
		return j.edit(ctx, ws, p)
	}
	done, bad := 0, 0
	defer func() {
		if bad > 0 {
			logOverflow(ws, bad, "rebase")
			if j.Report != nil {
				j.Report(bad)
			}
		}
	}()
	for {
		if err := ctx.Err(); err != nil { // a lost claim cancels the context: no further batch
			return err
		}
		r, err := j.batch(ctx, ws, p)
		bad += r.bad
		if errors.Is(err, ErrRebaseRetryLater) {
			slog.Error("customers: arr_rebase: rows are locked by other transactions; the job will retry", "workspace_id", ws, "job_kind", RebaseKind,
				"pending_rows", r.left, "attempt", run.Attempt)
		}
		if err != nil || r.last {
			return err
		}
		if done += r.n; run.Progress != nil {
			run.Progress(done, 0)
		}
	}
}
