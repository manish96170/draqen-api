package cycles_test

import (
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/cycles"
)

type cenv struct {
	*env
	w     *world
	comps *memComps
	mover *fakeMover
	enq   *fakeEnq
}

func newCEnv(t testing.TB) *cenv {
	t.Helper()
	e := newEnv(t)
	w := newWorld()
	c := &cenv{env: e, w: w, comps: &memComps{w: w, mem: e.mem}, mover: &fakeMover{w: w, fail: map[uuid.UUID]string{}}, enq: &fakeEnq{}}
	e.svc.WithCompletions(c.comps).WithMover(c.mover, c.enq)
	return c
}

// current makes a cycle that started 10 days ago (the clock is at day 30) with n unfinished, one done and one canceled issue.
func (c *cenv) current(t testing.TB, n int) (cycles.Cycle, []uuid.UUID) {
	t.Helper()
	cy := c.create(t, teamA, 20, 14)
	var ids []uuid.UUID
	for i := 0; i < n; i++ {
		ids = append(ids, c.w.add(wsID, teamA, &cy.ID, []string{"backlog", "started"}[i%2]))
	}
	c.w.add(wsID, teamA, &cy.ID, "completed")
	c.w.add(wsID, teamA, &cy.ID, "canceled")
	return cy, ids
}

func (c *cenv) next(t testing.TB) cycles.Cycle {
	t.Helper()
	nx := c.create(t, teamA, 40, 14)
	c.comps.target = &cycles.TargetCycle{ID: nx.ID, Number: nx.Number, StartsAt: nx.StartsAt}
	return nx
}

func rollover() cycles.CompleteInput {
	return cycles.CompleteInput{DefaultAction: cycles.ActionRollover}
}

func TestRULE_9_CompleteMovesExactlyTheUnfinishedIssues(t *testing.T) {
	c := newCEnv(t)
	cy, ids := c.current(t, 5)
	nx := c.next(t)
	res, err := c.svc.Complete(c.ctx, c.tx, cy.ID, rollover())
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range ids {
		if got := c.w.cycleOf(id); got == nil || *got != nx.ID {
			t.Fatalf("unfinished issue not rolled over: %v", got)
		}
	}
	for _, i := range c.w.issues {
		if (i.Category == "completed" || i.Category == "canceled") && (i.Cycle == nil || *i.Cycle != cy.ID) {
			t.Fatalf("a finished issue moved: %+v", i)
		}
	}
	if res.Cycle.CompletedAt == nil || res.Cycle.State != cycles.StateCompleted || res.Summary.RolledOver != 5 || res.Job != nil {
		t.Fatalf("result %+v", res)
	}
	if len(c.mover.calls) != 1 || c.mover.calls[0].Reason != "rollover" || c.mover.calls[0].From != cy.ID || len(c.mover.calls[0].IDs) != 5 || c.mover.calls[0].Workspace != wsID {
		t.Fatalf("mover calls %+v", c.mover.calls)
	}
	if got := c.ev.types(); got[len(got)-1] != "cycle.completed" {
		t.Fatalf("events %v", got)
	}
	if in := c.comps.inserted; len(in) != 1 || in[0].Mode != "manual" || !in[0].UndoUntil.Equal(c.clk.Now().Add(cycles.UndoWindow)) {
		t.Fatalf("completion row %+v", in)
	}
}

func TestRULE_9_DestinationVariants(t *testing.T) {
	c := newCEnv(t)
	cy, ids := c.current(t, 6)
	nx := c.next(t)
	in := cycles.CompleteInput{DefaultAction: cycles.ActionBacklog, Overrides: map[uuid.UUID]cycles.Action{ids[0]: cycles.ActionRollover, ids[1]: cycles.ActionKeep}}
	res, err := c.svc.Complete(c.ctx, c.tx, cy.ID, in)
	if err != nil {
		t.Fatal(err)
	}
	if got := c.w.cycleOf(ids[0]); got == nil || *got != nx.ID {
		t.Fatalf("override rollover: %v", got)
	}
	if got := c.w.cycleOf(ids[1]); got == nil || *got != cy.ID {
		t.Fatalf("keep must stay: %v", got)
	}
	for _, id := range ids[2:] {
		if c.w.cycleOf(id) != nil {
			t.Fatal("backlog must clear the cycle")
		}
	}
	if s := res.Summary; s.RolledOver != 1 || s.Kept != 1 || s.MovedToBacklog != 4 {
		t.Fatalf("summary %+v", s)
	}
}

func TestRULE_9_RolloverWithoutTargetCreatesTheNextCycle(t *testing.T) {
	c := newCEnv(t)
	cy, ids := c.current(t, 3)
	if _, err := c.svc.Complete(c.ctx, c.tx, cy.ID, rollover()); err != nil {
		t.Fatal(err)
	}
	to := c.w.cycleOf(ids[0])
	if to == nil || *to == cy.ID {
		t.Fatalf("rolled to %v", to)
	}
	made, err := c.mem.Get(c.ctx, nil, wsID, *to)
	if err != nil || !made.StartsAt.Equal(cy.CooldownEndsAt) {
		t.Fatalf("created target %+v %v", made, err)
	}
	if got := c.ev.types(); got[0] != "cycle.created" || got[len(got)-1] != "cycle.completed" {
		t.Fatalf("events %v", got)
	}
}

func TestRULE_9_CyclesOffDowngradesRolloverToBacklog(t *testing.T) {
	c := newCEnv(t)
	cy, ids := c.current(t, 2)
	c.pol.byTeam[teamA] = cycles.TeamPolicy{Enabled: false, Location: time.UTC}
	res, err := c.svc.Complete(c.ctx, c.tx, cy.ID, rollover())
	if err != nil {
		t.Fatal(err)
	}
	if c.w.cycleOf(ids[0]) != nil || res.Summary.MovedToBacklog != 2 || res.Summary.RolledOver != 0 {
		t.Fatalf("not downgraded: %+v", res.Summary)
	}
}

func TestRULE_9_EmptyCycleCompletes(t *testing.T) {
	c := newCEnv(t)
	res, err := c.svc.Complete(c.ctx, c.tx, c.create(t, teamA, 20, 14).ID, rollover())
	if err != nil || res.Cycle.State != cycles.StateCompleted || len(c.mover.calls) != 0 {
		t.Fatalf("%v %+v calls=%d", err, res, len(c.mover.calls))
	}
}

func TestRULE_9_CompletedCycleIs409AndNothingMoves(t *testing.T) {
	c := newCEnv(t)
	cy, _ := c.current(t, 2)
	c.next(t)
	if _, err := c.svc.Complete(c.ctx, c.tx, cy.ID, rollover()); err != nil {
		t.Fatal(err)
	}
	calls := len(c.mover.calls)
	if _, err := c.svc.Complete(c.ctx, c.tx, cy.ID, rollover()); !errors.Is(err, cycles.ErrCompleted) {
		t.Fatalf("second complete: %v", err)
	}
	if len(c.mover.calls) != calls {
		t.Fatal("the second complete moved issues")
	}
}
