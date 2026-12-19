package rebind

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/jobs"
)

// Job is workflow.rebind_run (RULE-29): batches of BatchSize issues move through the Mover, each batch in its own transaction, and the batch
// that leaves nothing behind switches the binding in the same transaction. A killed job is resumed by the queue: every pass reads what is left.
type Job struct {
	DB       db.DB
	Mover    Mover
	Store    Store
	Statuses StatusReader
	Emit     Emitter
	Bump     Bumper
}

// NewJob rejects a nil port: a rebind that cannot move issues or switch must not start.
func NewJob(j Job) (*Job, error) {
	if j.DB == nil || j.Mover == nil || j.Store == nil || j.Statuses == nil || j.Emit == nil || j.Bump == nil {
		return nil, ErrBadDeps
	}
	return &j, nil
}

// Register adds the job to the registry of the process.
func (j *Job) Register(r jobs.Registry) { r.Register(Kind, j.Run) }

// Run is the jobs.Func.
func (j *Job) Run(ctx context.Context, run jobs.Run) error {
	var p Payload
	if err := json.Unmarshal(run.Payload, &p); err != nil || !p.valid() || run.Workspace == uuid.Nil {
		return ErrBadPayload
	}
	targets, err := j.targets(ctx, run.Workspace, p)
	if err != nil {
		return err
	}
	to := Lookup(p.Mapping)
	done := 0
	for {
		n, last, err := j.step(ctx, run, p, to, targets)
		if err != nil {
			return err
		}
		if done += n; run.Progress != nil {
			run.Progress(done, done)
		}
		if last {
			return j.announce(ctx, run, p)
		}
	}
}

func (j *Job) targets(ctx context.Context, ws uuid.UUID, p Payload) (map[uuid.UUID]bool, error) {
	var sts map[uuid.UUID]bool
	err := j.DB.WithTx(ctx, db.TxOptions{ReadOnly: true, Workspace: ws}, func(ctx context.Context, tx db.Tx) error {
		list, err := j.Statuses.Statuses(ctx, tx, ws, p.ToWorkflowID)
		if err != nil {
			return err
		}
		if len(list) == 0 {
			return ErrWorkflowNotFound
		}
		sts = make(map[uuid.UUID]bool, len(list))
		for _, s := range list {
			sts[s.ID] = true
		}
		return nil
	})
	return sts, err
}

func (j *Job) step(ctx context.Context, run jobs.Run, p Payload, to map[uuid.UUID]uuid.UUID, targets map[uuid.UUID]bool) (moved int, last bool, err error) {
	err = j.DB.WithTx(ctx, db.TxOptions{Workspace: run.Workspace}, func(ctx context.Context, tx db.Tx) error {
		batch, err := j.Store.NextBatch(ctx, tx, run.Workspace, p.TeamID, p.IssueTypeID, p.ToWorkflowID, BatchSize)
		if err != nil {
			return err
		}
		if moved, err = j.move(ctx, tx, batch, to, targets); err != nil {
			return err
		}
		if len(batch) == BatchSize {
			return nil
		}
		left, err := j.Store.NextBatch(ctx, tx, run.Workspace, p.TeamID, p.IssueTypeID, p.ToWorkflowID, 1)
		if err != nil || len(left) > 0 {
			return err
		}
		last = true
		_, _, err = j.Store.Switch(ctx, tx, run.Workspace, p.TeamID, p.IssueTypeID, p.FromWorkflowID, p.ToWorkflowID)
		return err
	})
	return moved, last && err == nil, err
}

func (j *Job) move(ctx context.Context, tx db.Tx, batch []Issue, to map[uuid.UUID]uuid.UUID, targets map[uuid.UUID]bool) (int, error) {
	groups := map[uuid.UUID][]uuid.UUID{}
	var order []uuid.UUID
	for _, is := range batch {
		dst, ok := to[is.StatusID]
		if !ok || !targets[dst] {
			return 0, fmt.Errorf("%w: status %s", ErrUnmappedStatus, is.StatusID)
		}
		if _, seen := groups[dst]; !seen {
			order = append(order, dst)
		}
		groups[dst] = append(groups[dst], is.ID)
	}
	total := 0
	for _, dst := range order {
		n, err := j.Mover.MoveStatus(ctx, tx, groups[dst], dst, Via)
		if err != nil {
			return 0, err
		}
		if n != len(groups[dst]) {
			return 0, fmt.Errorf("%w: %d of %d", ErrShortMove, n, len(groups[dst]))
		}
		total += n
	}
	return total, nil
}
