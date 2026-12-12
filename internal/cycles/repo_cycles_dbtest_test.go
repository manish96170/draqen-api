//go:build dbtest

package cycles_test

import (
	"context"
	"encoding/base64"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/cycles"
	"github.com/manish96170/draqen-api/internal/platform/db"
)

func TestInsertGetAndStateMirror(t *testing.T) {
	r := newRig(t, "a")
	// now = day 30. Cycles: completed (0..7), cooldown (23..29 + 2d), current (28..35), upcoming (40..47).
	r.insert(t, r.team, 1, 0, 7, 1)
	r.insert(t, r.team, 2, 20, 9, 2) // ends day 29, cooldown to day 31: cooldown at day 30
	r.insert(t, r.team, 3, 32, 7, 1) // upcoming
	r.insert(t, r.team, 4, 12, 7, 0)
	want := map[int]cycles.State{1: cycles.StateCompleted, 2: cycles.StateCooldown, 3: cycles.StateUpcoming, 4: cycles.StateCompleted}
	r.tx(t, func(ctx context.Context, q db.Querier) error {
		pg, err := r.store.List(ctx, q, r.ws, cycles.ListQuery{TeamID: r.team})
		if err != nil || len(pg.Nodes) != 4 {
			t.Fatalf("list: %v %d", err, len(pg.Nodes))
		}
		for _, c := range pg.Nodes {
			if c.State != want[c.Number] || c.State != cycles.ComputeState(r.clk.Now(), c) {
				t.Errorf("cycle %d state %s, want %s (go mirror %s)", c.Number, c.State, want[c.Number], cycles.ComputeState(r.clk.Now(), c))
			}
		}
		return nil
	})
}

func TestManualEarlyCompleteIsCompletedInSQL(t *testing.T) {
	r := newRig(t, "b")
	c := r.insert(t, r.team, 1, 25, 10, 1) // current at day 30
	r.tdb.OwnerExec(t, "SELECT set_config('app.workspace_id', '"+r.ws.String()+"', false); UPDATE cycles SET completed_at = '"+day(30).Format(time.RFC3339)+"' WHERE id = '"+c.ID.String()+"'")
	r.tx(t, func(ctx context.Context, q db.Querier) error {
		got, err := r.store.Get(ctx, q, r.ws, c.ID)
		if err != nil || got.State != cycles.StateCompleted {
			t.Fatalf("early complete: %v state %s", err, got.State)
		}
		return nil
	})
}

func TestPaginationBothOrdersAndStateFilter(t *testing.T) {
	r := newRig(t, "c")
	for i := 1; i <= 7; i++ {
		r.insert(t, r.team, i, (i-1)*5, 4, 1)
	}
	r.insert(t, r.team2, 1, 0, 4, 1)
	for _, o := range []cycles.Order{cycles.OrderStartsDesc, cycles.OrderStartsAsc} {
		var got []int
		after := ""
		r.tx(t, func(ctx context.Context, q db.Querier) error {
			for pages := 0; pages < 10; pages++ {
				pg, err := r.store.List(ctx, q, r.ws, cycles.ListQuery{TeamID: r.team, First: 3, After: after, Order: o})
				if err != nil {
					t.Fatal(err)
				}
				for _, c := range pg.Nodes {
					got = append(got, c.Number)
				}
				if !pg.HasNext {
					break
				}
				after = pg.EndCursor
			}
			return nil
		})
		if len(got) != 7 {
			t.Fatalf("%s: got %v", o, got)
		}
		for i := 1; i < 7; i++ {
			if (o == cycles.OrderStartsDesc) != (got[i] < got[i-1]) {
				t.Fatalf("%s: wrong order %v", o, got)
			}
		}
		after = ""
	}
	r.tx(t, func(ctx context.Context, q db.Querier) error {
		pg, _ := r.store.List(ctx, q, r.ws, cycles.ListQuery{TeamID: r.team, States: []cycles.State{cycles.StateCurrent, cycles.StateUpcoming}})
		for _, c := range pg.Nodes {
			if c.State != cycles.StateCurrent && c.State != cycles.StateUpcoming {
				t.Errorf("filter leaked %s", c.State)
			}
		}
		if len(pg.Nodes) != 1 || pg.Nodes[0].Number != 7 { // day 30: cycle 7 (30..34) is current; the others are completed or cooldown
			t.Errorf("filtered nodes: %d", len(pg.Nodes))
		}
		if _, err := r.store.List(ctx, q, r.ws, cycles.ListQuery{TeamID: r.team, After: "garbage"}); !errors.Is(err, cycles.ErrBadCursor) {
			t.Errorf("bad cursor: %v", err)
		}
		if _, err := r.store.List(ctx, q, r.ws, cycles.ListQuery{TeamID: r.team, First: 251}); !errors.Is(err, cycles.ErrBadQuery) {
			t.Errorf("page size: %v", err)
		}
		return nil
	})
}

func TestCursorTamperAndForeignRejected(t *testing.T) {
	r := newRig(t, "g")
	for i := 1; i <= 4; i++ {
		r.insert(t, r.team, i, i*5, 4, 1)
	}
	r.tx(t, func(ctx context.Context, q db.Querier) error {
		pg, err := r.store.List(ctx, q, r.ws, cycles.ListQuery{TeamID: r.team, First: 2})
		if err != nil || !pg.HasNext {
			t.Fatal(err)
		}
		raw, _ := base64.RawURLEncoding.DecodeString(pg.EndCursor)
		mod := append([]byte(nil), raw...)
		mod[6] ^= 1
		forged := append([]byte(`{"s":"2000-01-01T00:00:00Z","i":"`+uuid.New().String()+`"}`), raw[len(raw)-32:]...)
		cases := map[string]cycles.ListQuery{
			"modified":    {TeamID: r.team, After: base64.RawURLEncoding.EncodeToString(mod)},
			"re-encoded":  {TeamID: r.team, After: base64.RawURLEncoding.EncodeToString(forged)},
			"truncated":   {TeamID: r.team, After: pg.EndCursor[:len(pg.EndCursor)-3]},
			"other team":  {TeamID: r.team2, After: pg.EndCursor},
			"other order": {TeamID: r.team, After: pg.EndCursor, Order: cycles.OrderStartsAsc},
		}
		for n, in := range cases {
			if _, err := r.store.List(ctx, q, r.ws, in); !errors.Is(err, cycles.ErrBadCursor) {
				t.Errorf("%s: %v", n, err)
			}
		}
		if _, err := r.store.List(ctx, q, id("otherws"), cycles.ListQuery{TeamID: r.team, After: pg.EndCursor}); !errors.Is(err, cycles.ErrBadCursor) {
			t.Errorf("other workspace: %v", err)
		}
		if _, err := (cycles.PgStore{}).List(ctx, q, r.ws, cycles.ListQuery{TeamID: r.team}); !errors.Is(err, cycles.ErrNoCursorKey) {
			t.Errorf("no key: %v", err)
		}
		return nil
	})
}

func TestOverlapVersionAndNumberErrors(t *testing.T) {
	r := newRig(t, "d")
	c := r.insert(t, r.team, 1, 0, 7, 1)
	err := r.h.WithTx(r.ctx, db.TxOptions{Workspace: r.ws}, func(ctx context.Context, tx db.Tx) error {
		_, err := r.store.Insert(ctx, tx, cycles.NewCycle{ID: uuid.New(), WorkspaceID: r.ws, TeamID: r.team, Number: 2, StartsAt: day(7), EndsAt: day(10), CooldownEndsAt: day(10)})
		return err
	})
	if !errors.Is(err, cycles.ErrOverlap) {
		t.Fatalf("overlap in cooldown: %v", err)
	}
	err = r.h.WithTx(r.ctx, db.TxOptions{Workspace: r.ws}, func(ctx context.Context, tx db.Tx) error {
		_, err := r.store.Insert(ctx, tx, cycles.NewCycle{ID: uuid.New(), WorkspaceID: r.ws, TeamID: r.team, Number: 1, StartsAt: day(50), EndsAt: day(52), CooldownEndsAt: day(52)})
		return err
	})
	if !errors.Is(err, cycles.ErrNumberTaken) {
		t.Fatalf("number: %v", err)
	}
	name := "Sprint"
	r.tx(t, func(ctx context.Context, q db.Querier) error {
		u, err := r.store.Update(ctx, q, r.ws, c.ID, 1, cycles.Patch{Name: &name})
		if err != nil || u.Version != 2 || u.Name == nil || *u.Name != name {
			t.Fatalf("update: %v %+v", err, u)
		}
		n, err := r.store.NextNumber(ctx, q, r.ws, r.team)
		if err != nil || n != 2 {
			t.Fatalf("next number %d %v", n, err)
		}
		return nil
	})
	err = r.h.WithTx(r.ctx, db.TxOptions{Workspace: r.ws}, func(ctx context.Context, tx db.Tx) error {
		_, err := r.store.Update(ctx, tx, r.ws, c.ID, 1, cycles.Patch{Name: &name})
		return err
	})
	if !errors.Is(err, cycles.ErrVersionConflict) {
		t.Fatalf("stale version: %v", err)
	}
}

func TestOtherWorkspaceIsNotFound(t *testing.T) {
	r := newRig(t, "e")
	c := r.insert(t, r.team, 1, 0, 7, 1)
	other := newRig(t, "f")
	err := other.h.WithTx(other.ctx, db.TxOptions{Workspace: other.ws}, func(ctx context.Context, tx db.Tx) error {
		_, err := r.store.Get(ctx, tx, other.ws, c.ID)
		return err
	})
	if !errors.Is(err, cycles.ErrNotFound) {
		t.Fatalf("cross-tenant get: %v", err)
	}
}
