package cycles_test

import (
	"errors"
	"testing"

	"github.com/manish96170/draqen-api/internal/cycles"
)

func TestRULE_4_DatesOnlyWhileUpcomingOrCurrent(t *testing.T) {
	e := newEnv(t) // now = day 30
	up := e.create(t, teamA, 40, 7)
	cur := e.create(t, teamA, 28, 7) // day 28..35, current
	done := e.create(t, teamB, 10, 7)
	var fe *cycles.FieldError
	if _, err := e.svc.Update(e.ctx, e.tx, done.ID, cycles.UpdateInput{EndsAt: ptr(dd(20))}); !errors.As(err, &fe) {
		t.Fatalf("completed cycle dates: %v", err)
	}
	if _, err := e.svc.Update(e.ctx, e.tx, cur.ID, cycles.UpdateInput{StartsAt: ptr(dd(27))}); !errors.As(err, &fe) || fe.Code != "started_start_locked" {
		t.Fatalf("start of a current cycle: %v", err)
	}
	r, err := e.svc.Update(e.ctx, e.tx, cur.ID, cycles.UpdateInput{EndsAt: ptr(dd(37)), CooldownEndsAt: ptr(dd(37))})
	if err != nil || !r.Cycle.EndsAt.Equal(dd(37)) || r.Cycle.Version != 2 {
		t.Fatalf("extend end: %v %+v", err, r.Cycle)
	}
	if _, err := e.svc.Update(e.ctx, e.tx, cur.ID, cycles.UpdateInput{CapacityUnit: ptr(cycles.UnitHours)}); !errors.As(err, &fe) || fe.Code != "unit_locked" {
		t.Fatalf("unit of a current cycle: %v", err)
	}
	if r, err := e.svc.Update(e.ctx, e.tx, up.ID, cycles.UpdateInput{CapacityUnit: ptr(cycles.UnitHours), StartsAt: ptr(dd(41))}); err != nil || r.Cycle.CapacityUnit != cycles.UnitHours {
		t.Fatalf("upcoming edit: %v", err)
	}
	// moving the end into the next cycle is an overlap
	var oe *cycles.OverlapError
	if _, err := e.svc.Update(e.ctx, e.tx, cur.ID, cycles.UpdateInput{EndsAt: ptr(dd(42)), CooldownEndsAt: ptr(dd(42))}); !errors.As(err, &oe) || oe.ConflictingID != up.ID {
		t.Fatalf("update overlap: %v", err)
	}
}

func TestUpdateNamesVersionsAndNoOp(t *testing.T) {
	e := newEnv(t)
	c := e.create(t, teamA, 40, 7)
	n := e.mem.rows[c.ID]
	n.Name = ptr("old")
	e.mem.rows[c.ID] = n
	before := len(e.ev.Evs)
	r, err := e.svc.Update(e.ctx, e.tx, c.ID, cycles.UpdateInput{Name: cycles.Opt[string]{Set: true, Val: ptr("  new  ")}, Expected: ptr(1)})
	if err != nil || *r.Cycle.Name != "new" || r.Cycle.Version != 2 {
		t.Fatalf("rename: %v %+v", err, r.Cycle)
	}
	var ce *cycles.ConflictError
	if _, err := e.svc.Update(e.ctx, e.tx, c.ID, cycles.UpdateInput{Expected: ptr(1)}); !errors.As(err, &ce) || ce.Current.Version != 2 {
		t.Fatalf("stale version: %v", err)
	}
	r, err = e.svc.Update(e.ctx, e.tx, c.ID, cycles.UpdateInput{Name: cycles.Opt[string]{Set: true, Val: nil}})
	if err != nil || r.Cycle.Name != nil {
		t.Fatalf("clear name: %v", err)
	}
	if _, err := e.svc.Update(e.ctx, e.tx, c.ID, cycles.UpdateInput{}); err != nil || len(e.ev.Evs) != before+2 {
		t.Fatalf("empty patch must stage nothing: %v %d", err, len(e.ev.Evs)-before)
	}
	if got := e.ev.Evs[len(e.ev.Evs)-1]; got.Type != "cycle.updated" {
		t.Fatalf("event %+v", got)
	}
}

func TestRULE_5_DeleteOnlyNeverStartedAndEmpty(t *testing.T) {
	e := newEnv(t)
	up, cur := e.create(t, teamA, 40, 7), e.create(t, teamA, 28, 7)
	if err := e.svc.Delete(e.ctx, e.tx, cur.ID); !errors.Is(err, cycles.ErrStarted) {
		t.Fatalf("started: %v", err)
	}
	e.mem.issues[up.ID] = 2
	if err := e.svc.Delete(e.ctx, e.tx, up.ID); !errors.Is(err, cycles.ErrHasIssues) {
		t.Fatalf("issues: %v", err)
	}
	e.mem.issues[up.ID] = 0
	if err := e.svc.Delete(e.ctx, e.tx, up.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.Get(e.ctx, e.tx, up.ID); !errors.Is(err, cycles.ErrNotFound) {
		t.Fatalf("get after delete: %v", err)
	}
	if got := e.ev.types(); got[len(got)-1] != "cycle.deleted" {
		t.Fatalf("events %v", got)
	}
	if err := e.svc.Delete(e.ctx, e.tx, up.ID); !errors.Is(err, cycles.ErrNotFound) {
		t.Fatalf("second delete: %v", err)
	}
}
