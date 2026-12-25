//go:build dbtest

package cycles_test

import (
	"context"
	"errors"
	"sync"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/cycles"
	"github.com/manish96170/draqen-api/internal/platform/db"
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

func TestDBCrossWorkspaceCycleIsNotFound(t *testing.T) {
	r := newCapRig(t, "ce")
	o := newCapRig(t, "cf")
	a := r.member(t, "a", "internal", "active", r.team)
	foreign, _ := o.create(o.actorCtx(), o.svc, o.team, 40, 14)
	if _, err := r.put(r.ctxOf(a), foreign.ID, cycles.CapacityInput{UserID: a, Capacity: 1}); !errors.Is(err, cycles.ErrNotFound) {
		t.Fatalf("put on a cycle of another workspace: %v", err)
	}
	if len(o.capRows(t, foreign.ID)) != 0 {
		t.Fatal("wrote across workspaces")
	}
}

func TestDBPrivateTeamIsHiddenFromANonMember(t *testing.T) {
	r := newCapRig(t, "cg")
	a := r.member(t, "a", "internal", "active", r.team)
	r.tdb.OwnerExec(t, `SELECT set_config('app.workspace_id', '`+r.ws.String()+`', false); UPDATE teams SET is_private = true WHERE id = '`+r.team.String()+`'`)
	outsider := r.member(t, "o", "internal", "active", uuid.Nil)
	cy, _ := r.create(r.actorCtx(), r.svc, r.team, 40, 14)
	if _, err := r.put(r.ctxOf(outsider), cy.ID, cycles.CapacityInput{UserID: a, Capacity: 1}); !errors.Is(err, cycles.ErrNotFound) {
		t.Fatalf("put: %v", err)
	}
	err := r.h.WithTx(r.ctxOf(outsider), db.TxOptions{Workspace: r.ws}, func(ctx context.Context, tx db.Tx) error {
		_, err := r.svc.CapacityStatus(ctx, tx, cy.ID)
		return err
	})
	if !errors.Is(err, cycles.ErrNotFound) {
		t.Fatalf("status: %v", err)
	}
}

// Concurrent puts of the same cycle serialise on the row lock and leave one row per member with a consistent total.
func TestDBConcurrentPutsLeaveOneRowPerMemberAndASummedTotal(t *testing.T) {
	r := newCapRig(t, "ch")
	var users []uuid.UUID
	for i := 0; i < 4; i++ {
		users = append(users, r.member(t, string(rune('a'+i)), "internal", "active", r.team))
	}
	cy, _ := r.create(r.actorCtx(), r.svc, r.team, 40, 14)
	var wg sync.WaitGroup
	errs := make([]error, 20)
	for i := range errs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			var in []cycles.CapacityInput
			for _, u := range users {
				in = append(in, cycles.CapacityInput{UserID: u, Capacity: float64(i + 1)})
			}
			_, errs[i] = r.put(r.ctxOf(users[0]), cy.ID, in...)
		}()
	}
	wg.Wait()
	for _, err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	rows := r.capRows(t, cy.ID)
	sum := 0.0
	for _, d := range rows {
		sum += d.Capacity
	}
	if len(rows) != 4 || r.total(t, cy.ID) != sum {
		t.Fatalf("%d rows, total %v, sum %v", len(rows), r.total(t, cy.ID), sum)
	}
}

func TestDBCopyForwardExactAndIdempotent(t *testing.T) {
	r := newCapRig(t, "ci")
	a := r.member(t, "a", "internal", "active", r.team)
	b := r.member(t, "b", "internal", "active", r.team)
	gone := r.member(t, "g", "internal", "active", r.team)
	prev, _ := r.create(r.actorCtx(), r.svc, r.team, 40, 14)
	next, _ := r.create(r.actorCtx(), r.svc, r.team, 60, 14)
	pct := 60
	if _, err := r.put(r.ctxOf(a), prev.ID, cycles.CapacityInput{UserID: a, Capacity: 12.5, Availability: &pct, TimeOffDays: 2}, cycles.CapacityInput{UserID: b, Capacity: 8},
		cycles.CapacityInput{UserID: gone, Capacity: 3}); err != nil {
		t.Fatal(err)
	}
	r.tdb.OwnerExec(t, `SELECT set_config('app.workspace_id', '`+r.ws.String()+`', false); DELETE FROM team_members WHERE user_id = '`+gone.String()+`'`)
	run := func() cycles.CopyResult {
		var res cycles.CopyResult
		err := r.h.WithTx(r.sysCtx(), db.TxOptions{Workspace: r.ws}, func(ctx context.Context, tx db.Tx) (err error) {
			res, err = r.svc.CopyForward(ctx, tx, next.ID)
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
		return res
	}
	if res := run(); res.Copied != 2 || res.Truncated {
		t.Fatalf("%+v", res)
	}
	rows := r.capRows(t, next.ID)
	if len(rows) != 2 || rows[a].Capacity != 12.5 || rows[a].Avail != 60 || rows[a].Off != 0 || !rows[a].Auto || rows[a].SetBy != nil {
		t.Fatalf("%+v", rows)
	}
	if _, ok := rows[gone]; ok {
		t.Fatal("a member that left the team was copied")
	}
	if r.total(t, next.ID) != 20.5 {
		t.Fatalf("total %v", r.total(t, next.ID))
	}
	if res := run(); res.Copied != 0 {
		t.Fatalf("second run copied %d", res.Copied)
	}
	if _, err := r.put(r.ctxOf(a), next.ID, cycles.CapacityInput{UserID: a, Capacity: 30}); err != nil {
		t.Fatal(err)
	}
	if res := run(); res.Copied != 0 || r.capRows(t, next.ID)[a].Capacity != 30 || r.capRows(t, next.ID)[a].Auto {
		t.Fatal("a later run overwrote an edited row")
	}
}
