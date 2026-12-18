//go:build dbtest

package cycles_test

import (
	"context"
	"errors"
	"testing"

	"github.com/manish96170/draqen-api/internal/cycles"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

func TestUpdateAndDeleteOnTheDatabase(t *testing.T) {
	r := newRig(t, "k")
	r.seedIssues(t)
	svc, ev := r.service(t)
	ctx := r.actorCtx()
	up, err := r.create(ctx, svc, r.team, 40, 7) // now is day 30: upcoming
	if err != nil {
		t.Fatal(err)
	}
	cur := r.insert(t, r.team, 9, 28, 7, 0) // current
	r.issue(t, "a", &up.ID, "backlog", 3)
	r.issue(t, "b", &cur.ID, "started", 1)
	err = r.h.WithTx(ctx, db.TxOptions{Workspace: r.ws}, func(ctx context.Context, tx db.Tx) error {
		if err := svc.Delete(ctx, tx, up.ID); !errors.Is(err, cycles.ErrHasIssues) {
			t.Fatalf("delete with issues: %v", err)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	err = r.h.WithTx(ctx, db.TxOptions{Workspace: r.ws}, func(ctx context.Context, tx db.Tx) error {
		if err := svc.Delete(ctx, tx, cur.ID); !errors.Is(err, cycles.ErrStarted) {
			t.Fatalf("delete started: %v", err)
		}
		_, err := svc.Update(ctx, tx, up.ID, cycles.UpdateInput{Name: cycles.Opt[string]{Set: true, Val: ptr("Sprint")}, EndsAt: ptr(dd(48)), CooldownEndsAt: ptr(dd(48))})
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	empty, err := r.create(ctx, svc, r.team, 60, 7)
	if err != nil {
		t.Fatal(err)
	}
	err = r.h.WithTx(ctx, db.TxOptions{Workspace: r.ws}, func(ctx context.Context, tx db.Tx) error { return svc.Delete(ctx, tx, empty.ID) })
	if err != nil {
		t.Fatalf("delete empty upcoming: %v", err)
	}
	r.tx(t, func(ctx context.Context, q db.Querier) error {
		if _, err := r.store.Get(ctx, q, r.ws, empty.ID); !errors.Is(err, cycles.ErrNotFound) {
			t.Fatalf("get deleted: %v", err)
		}
		pg, _ := r.store.List(ctx, q, r.ws, cycles.ListQuery{TeamID: r.team, IncludeDeleted: true})
		if len(pg.Nodes) != 3 {
			t.Fatalf("with deleted %d", len(pg.Nodes))
		}
		return nil
	})
	if got := ev.types(); len(got) != 4 || got[1] != "cycle.updated" || got[3] != "cycle.deleted" {
		t.Fatalf("events %v", got)
	}
}

func TestRULE_30_LiveCountsUnderTheViewerPredicate(t *testing.T) {
	r := newRig(t, "l")
	r.seedIssues(t)
	svc, _ := r.service(t)
	c, err := r.create(r.actorCtx(), svc, r.team, 40, 7)
	if err != nil {
		t.Fatal(err)
	}
	r.issue(t, "a", &c.ID, "completed", 5)
	r.issue(t, "b", &c.ID, "started", 2)
	r.issue(t, "c", &c.ID, "backlog", 1)
	r.tx(t, func(ctx context.Context, q db.Querier) error {
		n, err := r.store.LiveCounts(ctx, q, allVisible{r.ws}, reqctx.Actor{WorkspaceID: r.ws, MemberType: "internal"}, c)
		if err != nil || n.Scope != 3 || n.Started != 1 || n.Completed != 1 || n.ScopeEstimate != 8 || n.CompletedEstimate != 5 {
			t.Fatalf("points: %v %+v", err, n)
		}
		c.CapacityUnit = cycles.UnitIssues
		if n, err = r.store.LiveCounts(ctx, q, allVisible{r.ws}, reqctx.Actor{WorkspaceID: r.ws, MemberType: "internal"}, c); err != nil || n.ScopeEstimate != 3 {
			t.Fatalf("issues unit: %v %+v", err, n)
		}
		return nil
	})
}
