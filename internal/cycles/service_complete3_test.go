package cycles_test

import (
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/manish96170/draqen-api/internal/cycles"
)

func TestRULE_11_HugeCycleIsAJobAndReadsAtMostTheProbe(t *testing.T) {
	c := newCEnv(t)
	cy, ids := c.current(t, 25000)
	c.next(t)
	in := cycles.CompleteInput{DefaultAction: cycles.ActionRollover, Overrides: map[uuid.UUID]cycles.Action{ids[24999]: cycles.ActionKeep}}
	res, err := c.svc.Complete(c.ctx, c.tx, cy.ID, in)
	if err != nil || res.Job == nil || len(c.enq.jobs) != 1 || len(c.mover.calls) != 0 || c.comps.maxRead != cycles.ProbeLimit {
		t.Fatalf("%v %+v jobs=%d calls=%d read=%d", err, res, len(c.enq.jobs), len(c.mover.calls), c.comps.maxRead)
	}
	if len(c.comps.items[0]) != 1 || c.comps.items[0][0].Action != cycles.ActionKeep {
		t.Fatalf("only the explicit override is recorded: %+v", c.comps.items[0])
	}
	c.comps.running = true
	if _, err := c.svc.Complete(c.ctx, c.tx, cy.ID, rollover()); !errors.Is(err, cycles.ErrCompleted) {
		t.Fatalf("second complete while pending: %v", err)
	}
}

func TestRULE_11_Exactly201GoesAsync(t *testing.T) {
	c := newCEnv(t)
	cy, _ := c.current(t, 201)
	res, err := c.svc.Complete(c.ctx, c.tx, cy.ID, rollover())
	if err != nil || res.Job == nil {
		t.Fatalf("%v %+v", err, res)
	}
}

func TestComplete_TypedNilCollaboratorsFailClosed(t *testing.T) {
	e := newEnv(t)
	cy := e.create(t, teamA, 20, 7)
	var tm *fakeMover
	var te *fakeEnq
	var tc *memComps
	e.svc.WithCompletions(tc).WithMover(tm, te)
	if _, err := e.svc.Complete(e.ctx, e.tx, cy.ID, rollover()); !errors.Is(err, cycles.ErrNoMover) {
		t.Fatalf("%v", err)
	}
	if _, err := e.svc.CompletePreview(e.ctx, e.tx, cy.ID, 0, ""); !errors.Is(err, cycles.ErrNoMover) {
		t.Fatalf("preview: %v", err)
	}
	e.svc.WithCompletions(&memComps{w: newWorld(), mem: e.mem}).WithMover(&fakeMover{}, te)
	if _, err := e.svc.Complete(e.ctx, e.tx, cy.ID, rollover()); !errors.Is(err, cycles.ErrNoMover) {
		t.Fatalf("typed nil enqueuer: %v", err)
	}
}

func overrides(n int) map[uuid.UUID]cycles.Action {
	m := make(map[uuid.UUID]cycles.Action, n)
	for i := 0; i < n; i++ {
		m[uuid.New()] = cycles.ActionKeep
	}
	return m
}

func TestComplete_OverrideCapIsEnforcedByTheService(t *testing.T) {
	c := newCEnv(t)
	cy, _ := c.current(t, 3)
	var fe *cycles.FieldError
	in := cycles.CompleteInput{DefaultAction: cycles.ActionKeep, Overrides: overrides(cycles.MaxOverrides + 1)}
	_, err := c.svc.Complete(c.ctx, c.tx, cy.ID, in)
	if !errors.As(err, &fe) || fe.Path != "overrides" || fe.Code != "too_many" {
		t.Fatalf("cap+1: %v", err)
	}
	if c.mem.getCalls != 0 || c.comps.calls != 0 || len(c.mover.calls) != 0 {
		t.Fatalf("db touched: store=%d comps=%d", c.mem.getCalls, c.comps.calls)
	}
	in.Overrides = overrides(cycles.MaxOverrides)
	_, err = c.svc.Complete(c.ctx, c.tx, cy.ID, in)
	if errors.As(err, &fe) && fe.Code == "too_many" {
		t.Fatalf("exactly the cap must pass the cap check: %v", err)
	}
}
