package cycles

import (
	"context"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/jobs"
)

// WithCompletions sets the preview store. Without it CompletePreview and Complete answer ErrNoMover (fail closed).
func (s *Cycles) WithCompletions(c Completions) *Cycles {
	s.comps = c
	return s
}

// WithMover sets the issue mover and the rollover job queue that Complete needs besides the completions store; both are required together, so a
// half wired module cannot move issues without the job path.
func (s *Cycles) WithMover(m IssueMover, e RolloverEnqueuer) *Cycles {
	s.mover, s.enq = m, e
	return s
}

func (s *Cycles) completeWired() bool { return s.comps != nil && s.mover != nil && s.enq != nil }

// PgRollover queues planning.cycle_rollover with jobs.Enqueue on the transaction of the completion.
type PgRollover struct{}

var _ RolloverEnqueuer = PgRollover{}

func (PgRollover) Enqueue(ctx context.Context, tx db.Tx, ws uuid.UUID, p RolloverJob) (uuid.UUID, error) {
	return jobs.Enqueue(ctx, tx, jobs.Job{Kind: KindRollover, Workspace: ws, Payload: p, GroupKey: "cycle-complete:" + p.CycleID.String(),
		DedupeKey: "cycle-complete:" + p.CycleID.String() + ":" + p.CompletionID.String()})
}
