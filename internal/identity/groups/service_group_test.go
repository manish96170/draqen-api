package groups

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

func str(s string) *string { return &s }

func TestCreateStagesEventsAndOneInvalidation(t *testing.T) {
	r := newRig(t)
	u1, u2 := r.st.user(21, "internal"), r.st.user(22, "internal")
	g, err := r.create(t, CreateInput{Name: "  Core  ", UserIDs: []uuid.UUID{u2, u1, u1}})
	if err != nil {
		t.Fatal(err)
	}
	if g.Name != "Core" || g.MemberType != "internal" || g.Source != "manual" || g.MemberCount != 2 || g.Version != 1 {
		t.Errorf("group %+v", g)
	}
	if want := []string{"group.created", "group.member_added", "group.member_added"}; !slices.Equal(r.ev.types, want) {
		t.Errorf("events %v, want %v", r.ev.types, want)
	}
	if r.inv.begins != 1 || len(r.inv.marks) != 1 || r.inv.marks[0].Reason != "group.created" || len(r.inv.marks[0].Users) != 2 {
		t.Errorf("begins %d marks %+v", r.inv.begins, r.inv.marks)
	}
}

func TestCreateRefusals(t *testing.T) {
	r := newRig(t)
	guest := r.st.user(23, "guest")
	cases := map[string]CreateInput{
		"empty name":      {Name: "  "},
		"long name":       {Name: string(make([]rune, 81))},
		"bad type":        {Name: "a", MemberType: "robot"},
		"customer on int": {Name: "b", CustomerID: &guest},
		"unknown user":    {Name: "c", UserIDs: []uuid.UUID{uid(99)}},
		"type mismatch":   {Name: "d", UserIDs: []uuid.UUID{guest}},
	}
	for name, in := range cases {
		if _, err := r.create(t, in); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
	if len(r.inv.marks) != 0 {
		t.Errorf("refused creates marked %+v", r.inv.marks)
	}
	if _, err := r.create(t, CreateInput{Name: "dup"}); err != nil {
		t.Fatal(err)
	}
	if _, err := r.create(t, CreateInput{Name: "DUP"}); !errors.Is(err, ErrNameTaken) {
		t.Errorf("duplicate name: %v", err)
	}
}

func TestUpdateVersionAndNoop(t *testing.T) {
	r := newRig(t)
	g, _ := r.create(t, CreateInput{Name: "a"})
	r.ev.types, r.inv.marks = nil, nil
	var out Group
	upd := func(in UpdateInput) error {
		return r.run(t, func(ctx context.Context, tx db.Tx) (e error) { out, e = r.svc.Update(ctx, tx, g.ID, in); return })
	}
	if err := upd(UpdateInput{ExpectedVersion: 1, Name: str("b"), Description: str("d")}); err != nil || out.Version != 2 || out.Name != "b" {
		t.Fatalf("update: %v %+v", err, out)
	}
	var ce *ConflictError
	if err := upd(UpdateInput{ExpectedVersion: 1, Name: str("c")}); !errors.As(err, &ce) || ce.Current.Version != 2 {
		t.Errorf("stale version: %v", err)
	}
	r.ev.types, r.inv.marks = nil, nil
	if err := upd(UpdateInput{ExpectedVersion: 2, Name: str("b")}); err != nil || len(r.ev.types) != 0 || len(r.inv.marks) != 0 {
		t.Errorf("noop: %v events %v marks %v", err, r.ev.types, r.inv.marks)
	}
	if err := upd(UpdateInput{ExpectedVersion: 2, Description: str("")}); err != nil || out.Description != nil || len(r.ev.types) != 1 {
		t.Errorf("clear description: %v %+v %v", err, out, r.ev.types)
	}
}

func TestOtherWorkspaceGroupIsNotFound(t *testing.T) {
	r := newRig(t)
	other := Group{ID: uid(77), WorkspaceID: uid(2), Name: "x", Version: 1}
	r.st.groups[other.ID] = &other
	err := r.run(t, func(ctx context.Context, tx db.Tx) error { _, e := r.svc.Archive(ctx, tx, other.ID); return e })
	if !errors.Is(err, ErrNotFound) {
		t.Errorf("archive: %v", err)
	}
	err = r.run(t, func(ctx context.Context, tx db.Tx) error { _, e := r.svc.Get(ctx, tx, other.ID); return e })
	if !errors.Is(err, ErrNotFound) {
		t.Errorf("get: %v", err)
	}
}

func TestPermissionsFailClosed(t *testing.T) {
	r := newRig(t)
	r.az.DenyAtoms("group.manage")
	if _, err := r.create(t, CreateInput{Name: "x"}); err == nil || len(r.st.groups) != 0 || r.inv.begins != 0 {
		t.Errorf("create without group.manage: %v", err)
	}
	r.az.DenyAtoms("group.read")
	err := r.run(t, func(ctx context.Context, tx db.Tx) error { _, e := r.svc.List(ctx, tx, ListQuery{}); return e })
	if err == nil {
		t.Error("list without group.read")
	}
}

func TestNewNeedsEveryDependency(t *testing.T) {
	if _, err := New(nil, &recEvents{}, nil, &recInv{}, nil); !errors.Is(err, ErrBadDeps) {
		t.Error(err)
	}
}
