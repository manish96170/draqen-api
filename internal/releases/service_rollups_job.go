package releases

import (
	"context"
	"encoding/json"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/jobs"
)

// RollupKind is the job kind of one recompute. The job_kinds seed has NO row for it (only planning.reconcile, shared with the cycles rollups): lane A adds
// the row before RollupEnqueuer is wired. The handler is not registered until then.
const (
	RollupKind  = "planning.version_rollup"
	RollupDelay = 5 * time.Second
)

// RollupPayload is the payload of the job; the workspace is the one of the job row, never of the payload.
type RollupPayload struct {
	Versions []uuid.UUID `json:"version_ids"`
}

// RollupJobOpts: one job per triggering event (a redelivery makes no second job, a running job never swallows a later event), serialised per workspace.
func RollupJobOpts(ws uuid.UUID, trigger string) jobs.JobOpts {
	return jobs.JobOpts{DedupeKey: RollupKind + ":" + ws.String() + ":" + trigger, GroupKey: jobs.GroupKey(RollupKind, ws), Delay: RollupDelay}
}

// JobEnqueuer is the RollupEnqueuer over jobs.EnqueueKind, in the transaction of the consumer.
type JobEnqueuer struct{}

func (JobEnqueuer) Enqueue(ctx context.Context, ws uuid.UUID, versions []uuid.UUID, trigger string) error {
	ti, ok := db.TxInfoFrom(ctx)
	tx, isTx := ti.Q.(db.Tx)
	if !ok || !isTx {
		return ErrBadRollup
	}
	_, err := jobs.EnqueueKind(ctx, tx, RollupKind, RollupPayload{Versions: versions}, RollupJobOpts(ws, trigger))
	return err
}

// RollupJob recomputes the counters of the payload's versions, one transaction per version.
type RollupJob struct {
	DB    db.DB
	Store RollupStore
}

func (j RollupJob) Register(r jobs.Registry) { r.Register(RollupKind, j.Run) }

func (j RollupJob) Run(ctx context.Context, run jobs.Run) error {
	var p RollupPayload
	if run.Workspace == uuid.Nil || j.DB == nil || j.Store == nil || json.Unmarshal(run.Payload, &p) != nil || len(p.Versions) > MaxRollupVersions {
		return ErrBadRollup
	}
	for _, id := range sortedIDs(p.Versions) {
		if err := ctx.Err(); err != nil {
			return err
		}
		if _, err := RecomputeVersion(ctx, j.DB, j.Store, run.Workspace, id); err != nil {
			return err
		}
	}
	return nil
}
