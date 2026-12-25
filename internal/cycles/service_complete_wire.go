package cycles

import (
	"context"
	"reflect"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/jobs"
)

// WithCompletions sets the preview store. Without it CompletePreview and Complete answer ErrNoMover (fail closed).
func (s *Cycles) WithCompletions(c Completions) *Cycles {
	s.comps = nil
	if !isNil(c) {
		s.comps = c
	}
	return s
}

// WithMover sets the issue mover and the rollover job queue that Complete needs besides the completions store; both are required together, so a
// half wired module cannot move issues without the job path.
func (s *Cycles) WithMover(m IssueMover, e RolloverEnqueuer) *Cycles {
	s.mover, s.enq = nil, nil
	if !isNil(m) {
		s.mover = m
	}
	if !isNil(e) {
		s.enq = e
	}
	return s
}

func (s *Cycles) completeWired() bool {
	return !isNil(s.comps) && !isNil(s.mover) && !isNil(s.enq)
}

// isNil is true for nil and for a typed nil pointer, map, slice, func or chan in an interface (it would panic when called).
func isNil(v any) bool {
	if v == nil {
		return true
	}
	rv := reflect.ValueOf(v)
	switch rv.Kind() {
	case reflect.Pointer, reflect.Map, reflect.Slice, reflect.Func, reflect.Chan, reflect.Interface:
		return rv.IsNil()
	}
	return false
}

// PgRollover queues planning.cycle_rollover with jobs.Enqueue on the transaction of the completion.
type PgRollover struct{}

var _ RolloverEnqueuer = PgRollover{}

func (PgRollover) Enqueue(ctx context.Context, tx db.Tx, ws uuid.UUID, p RolloverJob) (uuid.UUID, error) {
	return jobs.Enqueue(ctx, tx, jobs.Job{Kind: KindRollover, Workspace: ws, Payload: p, GroupKey: "cycle-complete:" + p.CycleID.String(),
		DedupeKey: "cycle-complete:" + p.CycleID.String() + ":" + p.CompletionID.String()})
}
