package cycles

import (
	"context"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/authz"
	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

// completion is what the reads before the permission check found.
type completion struct {
	cur       Cycle
	pol       TeamPolicy
	perr      error
	verr      error
	running   bool
	unfinish  []UnfinishedIssue
	next      *TargetCycle
	requested *TargetCycle
	async     bool
}

func (s *Cycles) gather(ctx context.Context, tx db.Tx, a reqctx.Actor, id uuid.UUID, in CompleteInput) (completion, error) {
	var r completion
	var err error
	if r.cur, err = s.store.Lock(ctx, tx, a.WorkspaceID, id); err != nil {
		return r, err
	}
	r.verr = s.visible(ctx, tx, a, r.cur.TeamID)
	r.pol, r.perr = s.policy.Team(ctx, tx, a.WorkspaceID, r.cur.TeamID)
	if r.running, err = s.comps.InProgress(ctx, tx, a.WorkspaceID, id); err != nil {
		return r, err
	}
	if r.unfinish, err = s.comps.Unfinished(ctx, tx, a.WorkspaceID, r.cur, ProbeLimit); err != nil {
		return r, err
	}
	r.async = len(r.unfinish) >= ProbeLimit
	if r.next, err = s.comps.NextTarget(ctx, tx, a.WorkspaceID, r.cur); err != nil {
		return r, err
	}
	if in.TargetCycleID != nil {
		r.requested, err = s.targetOf(ctx, tx, a.WorkspaceID, r.cur, *in.TargetCycleID)
	}
	return r, err
}

// targetOf resolves a requested target: a live, not completed cycle of the same team other than the one being completed. Anything else is a
// validation problem and never names a cycle of another team or workspace.
func (s *Cycles) targetOf(ctx context.Context, q db.Querier, ws uuid.UUID, cur Cycle, id uuid.UUID) (*TargetCycle, error) {
	t, err := s.store.Get(ctx, q, ws, id)
	if err != nil || t.TeamID != cur.TeamID || t.ID == cur.ID || t.CompletedAt != nil {
		return nil, fieldErr("target_cycle_id", "invalid_target", "The target must be another open cycle of the same team.")
	}
	return &TargetCycle{ID: t.ID, Number: t.Number, StartsAt: t.StartsAt}, nil
}

// Complete completes a cycle (RULE-9, RULE-11). Under the row lock of the cycle it refuses a cycle that is completed, completing in a job or not started
// (ErrCompleted, ErrNotStarted: both 409, so of two concurrent clicks exactly one wins), plans one action per unfinished issue, and then either moves
// them in this transaction (up to SyncLimit) or records the plan and queues planning.cycle_rollover. The state change, the moves and the events share tx:
// a failure of the issue mover rolls everything back.
func (s *Cycles) Complete(ctx context.Context, tx db.Tx, id uuid.UUID, in CompleteInput) (CompleteResult, error) {
	a, err := actorOf(ctx)
	if err != nil {
		return CompleteResult{}, err
	}
	if !s.completeWired() {
		return CompleteResult{}, ErrNoMover
	}
	r, err := s.gather(ctx, tx, a, id, in)
	if err != nil {
		return CompleteResult{}, err
	}
	if err := s.gate.Require(ctx, a, atomCycleComplete, authz.Scope{TeamID: r.cur.TeamID}, true); err != nil {
		return CompleteResult{}, err
	}
	if r.verr != nil {
		return CompleteResult{}, r.verr
	}
	if r.perr != nil {
		return CompleteResult{}, r.perr
	}
	if r.cur.CompletedAt != nil || r.running {
		return CompleteResult{}, ErrCompleted
	}
	if r.cur.State == StateUpcoming {
		return CompleteResult{}, ErrNotStarted
	}
	if err := checkInput(in); err != nil {
		return CompleteResult{}, err
	}
	if len(r.unfinish) < ProbeLimit {
		if err := checkOverrides(in, r.unfinish); err != nil {
			return CompleteResult{}, err
		}
	} else if r.unfinish, err = s.overrideIssues(ctx, tx, a.WorkspaceID, r.cur.ID, in); err != nil {
		return CompleteResult{}, err
	}
	return s.finish(ctx, tx, a, r, in)
}

func (s *Cycles) finish(ctx context.Context, tx db.Tx, a reqctx.Actor, r completion, in CompleteInput) (CompleteResult, error) {
	var created *Cycle
	target := r.requested
	if target == nil {
		target = r.next
	}
	if target == nil && r.pol.Enabled && wantsRollover(in, r.unfinish, r.async) {
		c, err := s.targetUnderLock(ctx, tx, r)
		if err != nil {
			return CompleteResult{}, err
		}
		created, target = &c, &TargetCycle{ID: c.ID, Number: c.Number, StartsAt: c.StartsAt}
	}
	var to uuid.UUID
	if target != nil {
		to = target.ID
	}
	items := plan(in, r.unfinish, to)
	now := clock.From(ctx).Now()
	nc := NewCompletion{ID: newID(), WorkspaceID: a.WorkspaceID, CycleID: r.cur.ID, Mode: "manual", Summary: "", UndoUntil: now.Add(UndoWindow)}
	if a.UserID != uuid.Nil {
		nc.CompletedBy = &a.UserID
	}
	if to != uuid.Nil {
		nc.Target = &to
	}
	if r.async {
		return s.queue(ctx, tx, r.cur, nc, items, in.DefaultAction)
	}
	return s.applyComplete(ctx, tx, r, nc, items, created)
}
