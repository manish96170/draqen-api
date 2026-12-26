package cycles_test

import (
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/cycles"
	"github.com/manish96170/draqen-api/internal/platform/apperr"
)

func (e *capEnv) seed(t *testing.T, rows ...cycles.CapacityRow) {
	t.Helper()
	m := map[uuid.UUID]cycles.CapacityRow{}
	for _, r := range rows {
		if r.Availability == 0 {
			r.Availability = 100
		}
		m[r.UserID] = r
	}
	e.cap.rows[e.cy.ID] = m
}

func approx(a, b float64) bool { d := a - b; return d < 0.005 && d > -0.005 }

// RULE-17 on a 14 day cycle starting on a Monday: ten working days.
func TestStatusAppliesRule17(t *testing.T) {
	e := newCapEnv(t)
	e.seed(t,
		cycles.CapacityRow{UserID: uA, Capacity: 20, Availability: 80, TimeOffDays: 1},
		cycles.CapacityRow{UserID: uB, Capacity: 10, Availability: 100})
	e.cap.load[e.cy.ID] = map[uuid.UUID][2]float64{uA: {16, 3}, uB: {10.5, 0}}
	e.cap.unassign[e.cy.ID] = 4
	l, err := e.svc.CapacityStatus(e.ctx, e.tx, e.cy.ID)
	if err != nil || len(l.Rows) != 2 {
		t.Fatalf("%+v %v", l, err)
	}
	a, b := l.Rows[0], l.Rows[1]
	if a.UserID != uA {
		a, b = b, a
	}
	// 20 * 0.8 - 1 * (20 / 10) = 14
	if !approx(a.Effective, 14) || !a.Over || a.Planned != 16 || a.Complete != 3 || a.Unit != cycles.UnitPoints {
		t.Fatalf("A %+v", a)
	}
	if !approx(b.Effective, 10) || !b.Over || b.Planned != 10.5 {
		t.Fatalf("B %+v", b)
	}
	if l.CapacityTotal != 30 || !approx(l.PlannedTotal, 30.5) || l.UnassignedPlanned != 4 {
		t.Fatalf("totals %+v", l)
	}
}

func TestStatusZeroCapacityIsNeverOverAndTimeOffFloorsAtZero(t *testing.T) {
	e := newCapEnv(t)
	e.seed(t,
		cycles.CapacityRow{UserID: uA, Capacity: 0},
		cycles.CapacityRow{UserID: uB, Capacity: 10, TimeOffDays: 99.9})
	e.cap.load[e.cy.ID] = map[uuid.UUID][2]float64{uA: {5, 0}, uB: {5, 0}}
	l, err := e.svc.CapacityStatus(e.ctx, e.tx, e.cy.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range l.Rows {
		if r.Effective != 0 || r.Over {
			t.Fatalf("%+v: effective 0 is never over capacity", r)
		}
	}
	e2 := newCapEnv(t)
	e2.seed(t, cycles.CapacityRow{UserID: uA, Capacity: 10, Availability: 50})
	e2.cap.load[e2.cy.ID] = map[uuid.UUID][2]float64{uA: {5, 0}}
	l, _ = e2.svc.CapacityStatus(e2.ctx, e2.tx, e2.cy.ID)
	if r := l.Rows[0]; r.Effective != 5 || r.Over {
		t.Fatalf("planned equal to effective is not over: %+v", r)
	}
}

func TestStatusIssuesUnitIgnoresTimeOffAndHoursKeepsIt(t *testing.T) {
	for _, c := range []struct {
		unit cycles.CapacityUnit
		want float64
	}{{cycles.UnitIssues, 10}, {cycles.UnitHours, 8}, {cycles.UnitPoints, 8}} {
		e := newCapEnv(t)
		e.mem.mu.Lock()
		cy := e.mem.rows[e.cy.ID]
		cy.CapacityUnit = c.unit
		e.mem.rows[e.cy.ID] = cy
		e.mem.mu.Unlock()
		e.seed(t, cycles.CapacityRow{UserID: uA, Capacity: 10, TimeOffDays: 2})
		l, err := e.svc.CapacityStatus(e.ctx, e.tx, e.cy.ID)
		if err != nil || l.Rows[0].Effective != c.want || l.Rows[0].Unit != c.unit {
			t.Fatalf("%s: %+v %v", c.unit, l, err)
		}
	}
}

func TestStatusWorkingDaysFollowTheWorkspaceCalendar(t *testing.T) {
	e := newCapEnv(t)
	e.cap.days = []int{1, 2, 3, 4, 5, 6} // six working days a week: 12 in 14 days
	e.seed(t, cycles.CapacityRow{UserID: uA, Capacity: 12, TimeOffDays: 3})
	l, _ := e.svc.CapacityStatus(e.ctx, e.tx, e.cy.ID)
	if r := l.Rows[0]; !approx(r.Effective, 12-3*(12.0/12)) {
		t.Fatalf("%+v", r)
	}
}

func TestStatusIsReadOnlyAndAsksCycleRead(t *testing.T) {
	e := newCapEnv(t)
	e.seed(t, cycles.CapacityRow{UserID: uA, Capacity: 1})
	before := len(e.ev.Evs)
	if _, err := e.svc.CapacityStatus(e.ctx, e.tx, e.cy.ID); err != nil {
		t.Fatal(err)
	}
	if len(e.gate.asked) != 1 || e.gate.asked[0] != "cycle.read" || len(e.ev.Evs) != before || e.cap.upserts != 0 {
		t.Fatalf("asked %v", e.gate.asked)
	}
}

func TestStatusIsolation(t *testing.T) {
	e := newCapEnv(t)
	e.seed(t, cycles.CapacityRow{UserID: uA, Capacity: 1})
	if _, err := e.svc.CapacityStatus(e.ctx, e.tx, uuid.New()); !errors.Is(err, cycles.ErrNotFound) {
		t.Fatalf("unknown id: %v", err)
	}
	e.mem.hidden[teamA] = true
	if _, err := e.svc.CapacityStatus(e.ctx, e.tx, e.cy.ID); !errors.Is(err, cycles.ErrNotFound) {
		t.Fatalf("hidden team: %v", err)
	}
	e.mem.hidden[teamA] = false
	e.env.gate.DenyAtoms("cycle.read")
	_, err := e.svc.CapacityStatus(e.ctx, e.tx, e.cy.ID)
	var ae *apperr.Error
	if !errors.As(err, &ae) || ae.Code != apperr.CodeNotFound {
		t.Fatalf("denied read hides the cycle: %v", err)
	}
}

func TestWorkingDaysAcrossDST(t *testing.T) {
	loc, _ := time.LoadLocation("Europe/Berlin")
	// 2026-03-23 (Monday) to 2026-04-06 crosses the change of 2026-03-29: still ten weekdays.
	got := cycles.WorkingDaysIn(loc, time.Date(2026, 3, 23, 0, 0, 0, 0, loc), time.Date(2026, 4, 6, 0, 0, 0, 0, loc), []int{1, 2, 3, 4, 5})
	if got != 10 {
		t.Fatalf("%d", got)
	}
}
