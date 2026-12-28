//go:build dbtest

package groups_test

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/identity/groups"
	"github.com/manish96170/draqen-api/internal/platform/db"
)

func TestCreateGetUpdateOnTheRealStore(t *testing.T) {
	r := newRig(t, "crud")
	d := "first"
	g, err := r.create(groups.CreateInput{Name: "Core", Description: &d, UserIDs: []uuid.UUID{r.user("dev1"), r.user("dev2")}})
	if err != nil {
		t.Fatal(err)
	}
	if g.MemberType != "internal" || g.Source != "manual" || g.MemberCount != 2 || g.Version != 1 || g.SortKey != "core" {
		t.Fatalf("group %+v", g)
	}
	var got groups.Group
	if err := r.run(func(ctx context.Context, tx db.Tx) (e error) { got, e = r.svc.Get(ctx, tx, g.ID); return }); err != nil || got.ID != g.ID {
		t.Fatalf("get: %v %+v", err, got)
	}
	n := "Core team"
	var up groups.Group
	if err := r.run(func(ctx context.Context, tx db.Tx) (e error) {
		up, e = r.svc.Update(ctx, tx, g.ID, groups.UpdateInput{ExpectedVersion: 1, Name: &n})
		return
	}); err != nil || up.Version != 2 || up.Name != n || up.Description == nil {
		t.Fatalf("update: %v %+v", err, up)
	}
	var ce *groups.ConflictError
	err = r.run(func(ctx context.Context, tx db.Tx) error {
		_, e := r.svc.Update(ctx, tx, g.ID, groups.UpdateInput{ExpectedVersion: 1, Name: &n})
		return e
	})
	if !errors.As(err, &ce) || ce.Current.Version != 2 {
		t.Errorf("stale version: %v", err)
	}
	if _, err := r.create(groups.CreateInput{Name: "CORE TEAM"}); !errors.Is(err, groups.ErrNameTaken) {
		t.Errorf("same name in another case: %v", err)
	}
	if r.count(t, qOfType, "group.created") != 1 || r.count(t, qOfType, "group.updated") != 1 || r.count(t, qOfType, "group.member_added") != 2 {
		t.Error("event counts of create and update")
	}
}

func TestListKeysetAndFilters(t *testing.T) {
	r := newRig(t, "list")
	for _, n := range []string{"b", "A", "c", "d"} {
		if _, err := r.create(groups.CreateInput{Name: n}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := r.create(groups.CreateInput{Name: "cust", MemberType: "customer", UserIDs: []uuid.UUID{r.user("cus")}}); err != nil {
		t.Fatal(err)
	}
	var seen []string
	var after *groups.Cursor
	for i := 0; i < 5; i++ {
		var p groups.Page
		if err := r.run(func(ctx context.Context, tx db.Tx) (e error) {
			p, e = r.svc.List(ctx, tx, groups.ListQuery{Limit: 2, After: after})
			return
		}); err != nil {
			t.Fatal(err)
		}
		for _, g := range p.Nodes {
			seen = append(seen, g.Name)
		}
		if !p.HasNext {
			break
		}
		after = p.End
	}
	if len(seen) != 5 || seen[0] != "A" || seen[1] != "b" || seen[4] != "d" {
		t.Errorf("keyset order %v", seen)
	}
	var p groups.Page
	if err := r.run(func(ctx context.Context, tx db.Tx) (e error) {
		p, e = r.svc.List(ctx, tx, groups.ListQuery{MemberType: "customer", Q: "US"})
		return
	}); err != nil || len(p.Nodes) != 1 || p.Nodes[0].Name != "cust" {
		t.Errorf("filter: %v %+v", err, p.Nodes)
	}
}

func TestCrossTenantGroupIsInvisible(t *testing.T) {
	r := newRig(t, "tenant")
	other := r.seedOther(t, "tenant")
	var theirs groups.Group
	if err := r.in(other, func(ctx context.Context, tx db.Tx) (e error) {
		theirs, e = r.svc.Create(ctx, tx, groups.CreateInput{Name: "Theirs"})
		return
	}); err != nil {
		t.Fatal(err)
	}
	n := "x"
	ops := map[string]func(ctx context.Context, tx db.Tx) error{
		"get": func(ctx context.Context, tx db.Tx) error { _, e := r.svc.Get(ctx, tx, theirs.ID); return e },
		"update": func(ctx context.Context, tx db.Tx) error {
			_, e := r.svc.Update(ctx, tx, theirs.ID, groups.UpdateInput{ExpectedVersion: 1, Name: &n})
			return e
		},
		"archive": func(ctx context.Context, tx db.Tx) error { _, e := r.svc.Archive(ctx, tx, theirs.ID); return e },
		"add": func(ctx context.Context, tx db.Tx) error {
			_, e := r.svc.AddMembers(ctx, tx, theirs.ID, []uuid.UUID{r.user("dev1")})
			return e
		},
		"remove": func(ctx context.Context, tx db.Tx) error {
			_, e := r.svc.RemoveMember(ctx, tx, theirs.ID, r.user("dev1"))
			return e
		},
	}
	for name, op := range ops {
		if err := r.run(op); !errors.Is(err, groups.ErrNotFound) {
			t.Errorf("%s: %v, want not found", name, err)
		}
	}
	if _, err := r.create(groups.CreateInput{Name: "Theirs"}); err != nil {
		t.Errorf("the same name in another workspace is free: %v", err)
	}
}
