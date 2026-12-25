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
