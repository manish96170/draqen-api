package cycles_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/cycles"
)

func TestRULE_9_UpcomingAndRunningJobAreConflicts(t *testing.T) {
	c := newCEnv(t)
	up := c.create(t, teamA, 50, 7)
	if _, err := c.svc.Complete(c.ctx, c.tx, up.ID, rollover()); !errors.Is(err, cycles.ErrNotStarted) {
		t.Fatalf("upcoming: %v", err)
	}
	cur := c.create(t, teamA, 20, 7)
	c.comps.running = true
	if _, err := c.svc.Complete(c.ctx, c.tx, cur.ID, rollover()); !errors.Is(err, cycles.ErrCompleted) {
		t.Fatalf("job running: %v", err)
	}
}

func TestRULE_9_MoverFailureAbortsAndLeavesTheCycleOpen(t *testing.T) {
	c := newCEnv(t)
	cy, _ := c.current(t, 2)
	c.next(t)
	c.mover.err = errMover
	if _, err := c.svc.Complete(c.ctx, c.tx, cy.ID, rollover()); !errors.Is(err, errMover) {
		t.Fatalf("%v", err)
	}
	if got, _ := c.mem.Get(c.ctx, nil, wsID, cy.ID); got.CompletedAt != nil {
		t.Fatal("state changed although the mover failed")
	}
	if len(c.comps.inserted) != 0 {
		t.Fatalf("completion written before the mover finished: %d rows", len(c.comps.inserted))
	}
	for _, e := range c.ev.types() {
		if e == "cycle.completed" {
			t.Fatal("cycle.completed staged although the mover failed")
		}
	}
}

func TestRULE_9_PerIssueFailuresAreReportedNotFatal(t *testing.T) {
	c := newCEnv(t)
	cy, ids := c.current(t, 3)
	c.next(t)
	c.mover.fail[ids[1]] = "not_in_cycle"
	res, err := c.svc.Complete(c.ctx, c.tx, cy.ID, rollover())
	if err != nil || len(res.Failed) != 1 || res.Failed[0].IssueID != ids[1] || res.Summary.RolledOver != 2 {
		t.Fatalf("%v %+v", err, res)
	}
	if len(c.comps.items[0]) != 2 {
		t.Fatalf("failed issue recorded as an item: %d", len(c.comps.items[0]))
	}
}

func TestRULE_11_Over200IsAJobAndMovesNothing(t *testing.T) {
	c := newCEnv(t)
	cy, _ := c.current(t, cycles.SyncLimit+1)
	c.next(t)
	res, err := c.svc.Complete(c.ctx, c.tx, cy.ID, rollover())
	if err != nil {
		t.Fatal(err)
	}
	if res.Job == nil || res.Job.Kind != "planning.cycle_rollover" || len(c.enq.jobs) != 1 || len(c.mover.calls) != 0 {
		t.Fatalf("job %+v enq=%d calls=%d", res.Job, len(c.enq.jobs), len(c.mover.calls))
	}
	if c.enq.jobs[0].CycleID != cy.ID || c.enq.jobs[0].CompletionID != c.comps.inserted[0].ID || len(c.comps.items[0]) != 0 || c.comps.maxRead != cycles.ProbeLimit {
		t.Fatalf("job payload or plan: %+v", c.enq.jobs[0])
	}
	if res.Cycle.CompletedAt != nil || strings.Contains(c.comps.inserted[0].Summary, `"v"`) {
		t.Fatal("the cycle must stay open while the job runs")
	}
	for _, e := range c.ev.types() {
		if e == "cycle.completed" {
			t.Fatal("cycle.completed before the last chunk")
		}
	}
}

func TestRULE_11_Exactly200IsSynchronous(t *testing.T) {
	c := newCEnv(t)
	cy, _ := c.current(t, cycles.SyncLimit)
	c.next(t)
	res, err := c.svc.Complete(c.ctx, c.tx, cy.ID, rollover())
	if err != nil || res.Job != nil || len(c.enq.jobs) != 0 || res.Summary.RolledOver != cycles.SyncLimit {
		t.Fatalf("%v %+v", err, res)
	}
}

func TestRULE_9_InputValidation(t *testing.T) {
	c := newCEnv(t)
	cy, _ := c.current(t, 2)
	nx := c.next(t)
	other := c.create(t, teamB, 20, 7)
	var fe *cycles.FieldError
	for name, in := range map[string]cycles.CompleteInput{
		"unknown default":  {DefaultAction: "later"},
		"unknown override": {DefaultAction: cycles.ActionKeep, Overrides: map[uuid.UUID]cycles.Action{uuid.New(): "x"}},
		"foreign issue":    {DefaultAction: cycles.ActionKeep, Overrides: map[uuid.UUID]cycles.Action{uuid.New(): cycles.ActionKeep}},
		"other team":       {DefaultAction: cycles.ActionRollover, TargetCycleID: &other.ID},
		"itself":           {DefaultAction: cycles.ActionRollover, TargetCycleID: &cy.ID},
	} {
		if _, err := c.svc.Complete(c.ctx, c.tx, cy.ID, in); !errors.As(err, &fe) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if len(c.mover.calls) != 0 {
		t.Fatal("a rejected request moved issues")
	}
	if _, err := c.svc.Complete(c.ctx, c.tx, cy.ID, cycles.CompleteInput{DefaultAction: cycles.ActionRollover, TargetCycleID: &nx.ID}); err != nil {
		t.Fatalf("explicit target: %v", err)
	}
}

func TestComplete_FailsClosedWithoutTheMover(t *testing.T) {
	e := newEnv(t)
	cy := e.create(t, teamA, 20, 7)
	if _, err := e.svc.Complete(e.ctx, e.tx, cy.ID, rollover()); !errors.Is(err, cycles.ErrNoMover) {
		t.Fatalf("%v", err)
	}
	e.svc.WithMover(&fakeMover{}, nil)
	e.svc.WithCompletions(&memComps{})
	if _, err := e.svc.Complete(e.ctx, e.tx, cy.ID, rollover()); !errors.Is(err, cycles.ErrNoMover) {
		t.Fatalf("mover without the job queue: %v", err)
	}
}

func TestComplete_AuthorizationAndTenantIsolation(t *testing.T) {
	c := newCEnv(t)
	cy, _ := c.current(t, 2)
	c.gate.DenyAtoms("cycle.complete")
	if _, err := c.svc.Complete(c.ctx, c.tx, cy.ID, rollover()); err == nil || errors.Is(err, cycles.ErrCompleted) {
		t.Fatalf("denied caller: %v", err)
	}
	if len(c.mover.calls) != 0 {
		t.Fatal("a denied caller moved issues")
	}
	if _, err := c.svc.Complete(c.ctx, c.tx, uuid.New(), rollover()); !errors.Is(err, cycles.ErrNotFound) {
		t.Fatalf("unknown cycle: %v", err)
	}
	if _, err := c.svc.CompletePreview(c.ctx, c.tx, uuid.New(), 0, ""); !errors.Is(err, cycles.ErrNotFound) {
		t.Fatalf("unknown cycle preview: %v", err)
	}
}
