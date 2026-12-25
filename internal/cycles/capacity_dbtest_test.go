//go:build dbtest

package cycles_test

import (
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/cycles"
)

func TestDBPutThenStatusMath(t *testing.T) {
	r := newCapRig(t, "ca")
	a := r.member(t, "a", "internal", "active", r.team)
	b := r.member(t, "b", "internal", "active", r.team)
	cy, err := r.create(r.actorCtx(), r.svc, r.team, 40, 14)
	if err != nil {
		t.Fatal(err)
	}
	r.seedIssues(t)
	r.issue(t, "x", &cy.ID, "started", 6)
	r.issue(t, "y", &cy.ID, "completed", 3)
	r.issue(t, "z", &cy.ID, "backlog", 4)
	r.tdb.OwnerExec(t, `SELECT set_config('app.workspace_id', '`+r.ws.String()+`', false);
INSERT INTO issue_assignees (workspace_id, issue_id, user_id, is_primary) SELECT workspace_id, id, '`+a.String()+`', true FROM issues WHERE title IN ('Issue x', 'Issue y');
INSERT INTO issue_assignees (workspace_id, issue_id, user_id, is_primary) SELECT workspace_id, id, '`+b.String()+`', false FROM issues WHERE title = 'Issue x'`)
	pct := 80
	if _, err := r.put(r.ctxOf(a), cy.ID, cycles.CapacityInput{UserID: a, Capacity: 10, Availability: &pct, TimeOffDays: 1}, cycles.CapacityInput{UserID: b, Capacity: 0}); err != nil {
		t.Fatal(err)
	}
	l := r.status(t, r.ctxOf(a), cy.ID)
	if len(l.Rows) != 2 {
		t.Fatalf("%+v", l)
	}
	by := map[uuid.UUID]cycles.CapacityStatus{}
	for _, s := range l.Rows {
		by[s.UserID] = s
	}
	// 10 * 0.8 - 1 * (10 / 10 working days) = 7; planned 6 open; completed 3
	if s := by[a]; s.Effective != 7 || s.Planned != 6 || s.Complete != 3 || s.Over {
		t.Fatalf("A %+v", s)
	}
	// a secondary assignee carries nothing (D-F11-3); zero capacity is never over
	if s := by[b]; s.Effective != 0 || s.Planned != 0 || s.Over {
		t.Fatalf("B %+v", s)
	}
	if l.CapacityTotal != 10 || l.PlannedTotal != 10 || l.UnassignedPlanned != 4 {
		t.Fatalf("totals %+v", l)
	}
	if r.total(t, cy.ID) != 10 {
		t.Fatalf("cycles.capacity_total %v", r.total(t, cy.ID))
	}
	if rows := r.capRows(t, cy.ID); rows[a].SetBy == nil || *rows[a].SetBy != a {
		t.Fatalf("set_by %+v", rows[a])
	}
}

func TestDBOwnOnlyMixedRequestWritesNothing(t *testing.T) {
	r := newCapRig(t, "cb")
	a := r.member(t, "a", "internal", "active", r.team)
	b := r.member(t, "b", "internal", "active", r.team)
	cy, _ := r.create(r.actorCtx(), r.svc, r.team, 40, 14)
	r.gate.ownOnly = true
	_, err := r.put(r.ctxOf(a), cy.ID, cycles.CapacityInput{UserID: a, Capacity: 5}, cycles.CapacityInput{UserID: b, Capacity: 5})
	if !isForbidden(err) {
		t.Fatalf("%v", err)
	}
	if n := len(r.capRows(t, cy.ID)); n != 0 || r.total(t, cy.ID) != 0 {
		t.Fatalf("rows %d total %v after a denied request", n, r.total(t, cy.ID))
	}
	if _, err := r.put(r.ctxOf(a), cy.ID, cycles.CapacityInput{UserID: a, Capacity: 5}); err != nil {
		t.Fatal(err)
	}
	if _, err := r.put(r.ctxOf(a), cy.ID, cycles.CapacityInput{UserID: a, Capacity: 6}, cycles.CapacityInput{UserID: b, Capacity: 5}); !isForbidden(err) {
		t.Fatal(err)
	}
	if rows := r.capRows(t, cy.ID); len(rows) != 1 || rows[a].Capacity != 5 {
		t.Fatalf("the own row of a denied request was applied: %+v", rows)
	}
}

func TestDBPutIsAllOrNothingWhenAnyRowIsRejected(t *testing.T) {
	r := newCapRig(t, "cc")
	a := r.member(t, "a", "internal", "active", r.team)
	outsider := r.member(t, "o", "internal", "active", uuid.Nil)
	cy, _ := r.create(r.actorCtx(), r.svc, r.team, 40, 14)
	_, err := r.put(r.ctxOf(a), cy.ID, cycles.CapacityInput{UserID: a, Capacity: 5}, cycles.CapacityInput{UserID: outsider, Capacity: 5})
	if fieldCode(err) != "rows[1].user_id:unknown_reference" {
		t.Fatalf("%v", err)
	}
	if len(r.capRows(t, cy.ID)) != 0 {
		t.Fatal("the valid row was written")
	}
}

func TestDBEligibility(t *testing.T) {
	r := newCapRig(t, "cd")
	a := r.member(t, "a", "internal", "active", r.team)
	suspended := r.member(t, "s", "internal", "suspended", r.team)
	customer := r.member(t, "c", "customer", "active", uuid.Nil)
	otherTeam := r.member(t, "t", "internal", "active", r.team2)
	cy, _ := r.create(r.actorCtx(), r.svc, r.team, 40, 14)
	for name, u := range map[string]uuid.UUID{"suspended": suspended, "customer": customer, "other team": otherTeam, "no such user": uuid.New()} {
		if _, err := r.put(r.ctxOf(a), cy.ID, cycles.CapacityInput{UserID: u, Capacity: 1}); fieldCode(err) != "rows[0].user_id:unknown_reference" {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := r.put(r.ctxOf(a), cy.ID, cycles.CapacityInput{UserID: a, Capacity: 1}); err != nil {
		t.Fatal(err)
	}
}

// Concurrent puts of the same cycle serialise on the row lock and leave one row per member with a consistent total.
