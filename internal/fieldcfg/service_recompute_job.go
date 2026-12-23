package fieldcfg

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/jobs"
)

// RecomputeKind is the job kind (seeded in job_kinds, event kind field_recompute).
const RecomputeKind = "fields.recompute"

// ErrBadRecompute: the job payload or its ports are unusable.
var ErrBadRecompute = errors.New("fieldcfg: bad recompute job")

// Combo is one (team, issue type) of a workspace; a nil IssueTypeID is the team-level context.
type Combo struct {
	TeamID      uuid.UUID
	IssueTypeID *uuid.UUID
}

// Combos lists the contexts to rebuild: every live team with its team-level context and its enabled issue types.
type Combos interface {
	List(ctx context.Context, q db.Querier, ws uuid.UUID) ([]Combo, error)
}

// RecomputeJob is fields.recompute (F06 8.6): it rebuilds every combo of one workspace, one transaction per combo, after a publish or a
// definition change bumped the fields epoch. A combo that fails does not stop the others: the failures are joined and the queue retries, and
// every pass reads the stored epoch, so a retry redoes only what is still stale.
type RecomputeJob struct {
	DB     db.DB
	Combos Combos
	Cache  *Cache
	Store  CacheStore
}

// NewRecomputeJob rejects a nil port.
func NewRecomputeJob(j RecomputeJob) (*RecomputeJob, error) {
	if j.DB == nil || j.Combos == nil || j.Cache == nil || j.Store == nil {
		return nil, ErrBadRecompute
	}
	return &j, nil
}

// Register adds the job to the registry of the process.
func (j *RecomputeJob) Register(r jobs.Registry) { r.Register(RecomputeKind, j.Run) }

// Run is the jobs.Func. The workspace is the one of the job row, never of the payload.
func (j *RecomputeJob) Run(ctx context.Context, run jobs.Run) error {
	if run.Workspace == uuid.Nil {
		return ErrBadRecompute
	}
	var combos []Combo
	var epoch int64
	err := j.DB.WithTx(ctx, db.TxOptions{ReadOnly: true, Workspace: run.Workspace}, func(ctx context.Context, tx db.Tx) error {
		var err error
		if epoch, err = j.Store.Epoch(ctx, tx, run.Workspace); err != nil {
			return err
		}
		combos, err = j.Combos.List(ctx, tx, run.Workspace)
		return err
	})
	if err != nil {
		return err
	}
	var errs []error
	for i, c := range combos {
		if _, err := j.Cache.Recompute(ctx, run.Workspace, c.TeamID, c.IssueTypeID, epoch); err != nil {
			errs = append(errs, fmt.Errorf("team %s: %w", c.TeamID, err))
		}
		if run.Progress != nil {
			run.Progress(i+1, len(combos))
		}
	}
	return errors.Join(errs...)
}

// RecomputePayload is the payload of an enqueue: empty today (the job rebuilds the whole workspace).
type RecomputePayload struct{}

// Marshal is the job payload bytes.
func (RecomputePayload) Marshal() json.RawMessage { return json.RawMessage(`{}`) }
