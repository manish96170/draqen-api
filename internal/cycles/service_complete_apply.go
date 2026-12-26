package cycles

import (
	"context"

	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/events"
)

// targetUnderLock creates the next cycle (RULE-9) under the team lock; a cycle another completion of the team created meanwhile is used instead.
func (s *Cycles) targetUnderLock(ctx context.Context, tx db.Tx, r completion) (Cycle, error) {
	if err := s.store.LockTeam(ctx, tx, r.cur.TeamID); err != nil {
		return Cycle{}, err
	}
	if t, err := s.comps.NextTarget(ctx, tx, r.cur.WorkspaceID, r.cur); err != nil || t != nil {
		if err != nil {
			return Cycle{}, err
		}
		return s.store.Get(ctx, tx, r.cur.WorkspaceID, t.ID)
	}
	return s.createTarget(ctx, tx, r.pol, r.cur)
}

// queue records the completion header (the explicit overrides as items; the default action in the pending summary, the target in the header) and queues
// the rollover job; the cycle stays open until the job finishes (RULE-11). Nothing is moved and no other issue is read here: the job enumerates the unfinished
// issues in keyset chunks and applies the default action to those without an item.
func (s *Cycles) queue(ctx context.Context, tx db.Tx, cur Cycle, nc NewCompletion, items []CompletionItem, def Action) (CompleteResult, error) {
	nc.Summary = pendingSummary(def)
	if err := s.comps.Insert(ctx, tx, nc, cur.ID, items); err != nil {
		return CompleteResult{}, err
	}
	jid, err := s.enq.Enqueue(ctx, tx, cur.WorkspaceID, RolloverJob{CycleID: cur.ID, CompletionID: nc.ID})
	if err != nil {
		return CompleteResult{}, err
	}
	return CompleteResult{Cycle: cur, UndoUntil: nc.UndoUntil, Job: &JobRef{ID: jid, Kind: KindRollover}}, nil
}

// applyComplete moves the issues, writes the completion and the state change, and stages the events last.
func (s *Cycles) applyComplete(ctx context.Context, tx db.Tx, r completion, nc NewCompletion, items []CompletionItem, created *Cycle) (CompleteResult, error) {
	m, err := s.rollover(ctx, tx, r.cur.WorkspaceID, r.cur.ID, items)
	if err != nil {
		return CompleteResult{}, err
	}
	sum := summaryOf(r.cur, m.rolled, m.backlog, m.kept)
	nc.Summary = summaryJSON(sum)
	if err := s.comps.Insert(ctx, tx, nc, r.cur.ID, m.items); err != nil {
		return CompleteResult{}, err
	}
	if err := s.comps.MarkCompleted(ctx, tx, r.cur.WorkspaceID, r.cur.ID, r.cur.Version, clock.From(ctx).Now()); err != nil {
		return CompleteResult{}, err
	}
	done, err := s.store.Get(ctx, tx, r.cur.WorkspaceID, r.cur.ID)
	if err != nil {
		return CompleteResult{}, err
	}
	var evs []events.Event
	if created != nil {
		evs = append(evs, evCreated(*created, "auto")...)
	}
	evs = append(evs, evCompleted(done, sum, nc.UndoUntil, nc.CompletedBy)...)
	return CompleteResult{Cycle: done, Summary: sum, UndoUntil: nc.UndoUntil, Failed: m.failed}, s.stage(ctx, tx, evs)
}
