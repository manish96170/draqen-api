package cycles_test

import (
	"errors"
	"math"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/cycles"
)

func TestPutHiddenTeamIsNotFoundWhetherOrNotTheAtomIsHeld(t *testing.T) {
	for _, deny := range []bool{false, true} {
		e := newCapEnv(t)
		e.mem.hidden[teamA] = true
		if deny {
			e.env.gate.DenyAtoms("cycle.capacity.edit")
		}
		_, err := e.svc.PutCapacity(e.ctx, e.tx, e.cy.ID, []cycles.CapacityInput{row(uA, 1)})
		if !errors.Is(err, cycles.ErrNotFound) || e.cap.upserts != 0 {
			t.Fatalf("deny=%v: %v", deny, err)
		}
	}
}

func TestPutForeignWorkspaceOrUnknownCycleIsNotFound(t *testing.T) {
	e := newCapEnv(t)
	if _, err := e.svc.PutCapacity(e.ctx, e.tx, uuid.New(), []cycles.CapacityInput{row(uA, 1)}); !errors.Is(err, cycles.ErrNotFound) {
		t.Fatalf("%v", err)
	}
}

func TestPutCapacityDisabledIs409AndWritesNothing(t *testing.T) {
	e := newCapEnv(t)
	e.set.off = true
	_, err := e.svc.PutCapacity(e.ctx, e.tx, e.cy.ID, []cycles.CapacityInput{row(uA, 1)})
	if !errors.Is(err, cycles.ErrCapacityDisabled) || e.cap.upserts != 0 {
		t.Fatalf("%v", err)
	}
}

func TestPutMemberOutsideTheTeamIsAValidationProblemAndNothingIsWritten(t *testing.T) {
	e := newCapEnv(t)
	e.cap.all = false
	e.cap.eligible[uA] = true
	_, err := e.svc.PutCapacity(e.ctx, e.tx, e.cy.ID, []cycles.CapacityInput{row(uA, 5), row(uB, 5)})
	if fieldCode(err) != "rows[1].user_id:unknown_reference" || e.cap.upserts != 0 {
		t.Fatalf("%v upserts %d", err, e.cap.upserts)
	}
}

func TestPutRowBounds(t *testing.T) {
	e := newCapEnv(t)
	pct := func(n int) *int { return &n }
	long := string(make([]rune, 501))
	for _, c := range []struct {
		name string
		rows []cycles.CapacityInput
		want string
	}{
		{"negative", []cycles.CapacityInput{row(uA, -1)}, "rows[0].capacity:out_of_range"},
		{"nan", []cycles.CapacityInput{row(uA, math.NaN())}, "rows[0].capacity:out_of_range"},
		{"inf", []cycles.CapacityInput{row(uA, math.Inf(1))}, "rows[0].capacity:out_of_range"},
		{"above the bound", []cycles.CapacityInput{row(uA, 10000.01)}, "rows[0].capacity:out_of_range"},
		{"time off", []cycles.CapacityInput{{UserID: uA, Capacity: 1, TimeOffDays: 100}}, "rows[0].time_off_days:out_of_range"},
		{"availability", []cycles.CapacityInput{{UserID: uA, Capacity: 1, Availability: pct(101)}}, "rows[0].availability_pct:out_of_range"},
		{"note", []cycles.CapacityInput{{UserID: uA, Capacity: 1, Note: &long}}, "rows[0].note:too_long"},
		{"duplicate", []cycles.CapacityInput{row(uA, 1), row(uA, 2)}, "rows[1].user_id:duplicate"},
		{"nil user", []cycles.CapacityInput{row(uuid.Nil, 1)}, "rows[0].user_id:required"},
	} {
		if _, err := e.svc.PutCapacity(e.ctx, e.tx, e.cy.ID, c.rows); fieldCode(err) != c.want {
			t.Errorf("%s: %v", c.name, err)
		}
	}
	if e.cap.upserts != 0 || len(e.gate.asked) != 0 {
		t.Fatalf("a bad request reached the store or the gate: %d %v", e.cap.upserts, e.gate.asked)
	}
	big := make([]cycles.CapacityInput, 201)
	for i := range big {
		big[i] = row(uuid.New(), 1)
	}
	if _, err := e.svc.PutCapacity(e.ctx, e.tx, e.cy.ID, big); fieldCode(err) != "rows:too_many" {
		t.Fatalf("201 rows: %v", err)
	}
	if res, err := e.svc.PutCapacity(e.ctx, e.tx, e.cy.ID, []cycles.CapacityInput{row(uA, 0)}); err != nil || res.Changed != 1 {
		t.Fatalf("zero capacity is allowed: %+v %v", res, err)
	}
}

func TestPutRefusesACycleHoldingTooManyMembers(t *testing.T) {
	e := newCapEnv(t)
	rows := make([]cycles.CapacityInput, 200)
	for i := range rows {
		rows[i] = row(uuid.New(), 1)
	}
	if _, err := e.svc.PutCapacity(e.ctx, e.tx, e.cy.ID, rows); err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.PutCapacity(e.ctx, e.tx, e.cy.ID, []cycles.CapacityInput{row(uuid.New(), 1)}); fieldCode(err) != "rows:too_many" {
		t.Fatalf("%v", err)
	}
}

func TestPutNotWiredFailsClosed(t *testing.T) {
	e := newEnv(t)
	cy := e.create(t, teamA, 40, 7)
	if _, err := e.svc.PutCapacity(e.ctx, e.tx, cy.ID, []cycles.CapacityInput{row(uA, 1)}); !errors.Is(err, cycles.ErrNoCapacity) {
		t.Fatalf("%v", err)
	}
	if _, err := e.svc.CapacityStatus(e.ctx, e.tx, cy.ID); !errors.Is(err, cycles.ErrNoCapacity) {
		t.Fatalf("%v", err)
	}
}
