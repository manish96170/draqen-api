package groups

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

func (r *rig) add(t *testing.T, g uuid.UUID, users ...uuid.UUID) (out Group, err error) {
	t.Helper()
	err = r.run(t, func(ctx context.Context, tx db.Tx) (e error) { out, e = r.svc.AddMembers(ctx, tx, g, users); return })
	return
}

func TestAddMembersHomogeneousAndIdempotent(t *testing.T) {
	r := newRig(t)
	in, guest := r.st.user(21, "internal"), r.st.user(22, "guest")
	g, _ := r.create(t, CreateInput{Name: "a"})
	r.ev.types, r.inv.marks = nil, nil
	if _, err := r.add(t, g.ID, in, guest); !errors.Is(err, ErrMemberTypeMismatch) || len(r.st.members[g.ID]) != 0 {
		t.Fatalf("mixed batch: %v members %v", err, r.st.members[g.ID])
	}
	if out, err := r.add(t, g.ID, in); err != nil || out.MemberCount != 1 || len(r.inv.marks) != 1 {
		t.Fatalf("add: %v %+v marks %v", err, out, r.inv.marks)
	}
	r.ev.types, r.inv.marks = nil, nil
	if _, err := r.add(t, g.ID, in); err != nil || len(r.ev.types) != 0 || len(r.inv.marks) != 0 {
		t.Errorf("second add: %v events %v marks %v", err, r.ev.types, r.inv.marks)
	}
	if _, err := r.add(t, g.ID, uid(98)); !errors.Is(err, ErrMemberNotFound) {
		t.Errorf("unknown user: %v", err)
	}
	r.st.users[in] = MemberState{UserID: in, MemberType: "internal", Status: "removed"}
	if _, err := r.add(t, g.ID, in); !errors.Is(err, ErrMemberNotFound) {
		t.Errorf("removed user: %v", err)
	}
	many := make([]uuid.UUID, MaxBatch+1)
	for i := range many {
		many[i] = uid(byte(i%250 + 1))
	}
	if _, err := r.add(t, g.ID, many...); err == nil {
		t.Error("more than 200 ids accepted")
	}
}

func TestSourceGroupsAreReadonly(t *testing.T) {
	r := newRig(t)
	u := r.st.user(21, "internal")
	for _, src := range []string{"scim", "oidc", "saml"} {
		g := Group{ID: uid(60), WorkspaceID: wsA, Name: src, MemberType: "internal", Source: src, Version: 1}
		r.st.groups[g.ID] = &g
		if _, err := r.add(t, g.ID, u); !errors.Is(err, ErrSourceReadonly) {
			t.Errorf("%s add: %v", src, err)
		}
		err := r.run(t, func(ctx context.Context, tx db.Tx) error { _, e := r.svc.RemoveMember(ctx, tx, g.ID, u); return e })
		if !errors.Is(err, ErrSourceReadonly) {
			t.Errorf("%s remove: %v", src, err)
		}
	}
	if len(r.ev.types) != 0 || len(r.inv.marks) != 0 {
		t.Errorf("events %v marks %v", r.ev.types, r.inv.marks)
	}
}

func TestRemoveMember(t *testing.T) {
	r := newRig(t)
	u := r.st.user(21, "internal")
	g, _ := r.create(t, CreateInput{Name: "a", UserIDs: []uuid.UUID{u}})
	r.ev.types, r.inv.marks = nil, nil
	rm := func() error {
		return r.run(t, func(ctx context.Context, tx db.Tx) error { _, e := r.svc.RemoveMember(ctx, tx, g.ID, u); return e })
	}
	if err := rm(); err != nil || !slices.Equal(r.ev.types, []string{"group.member_removed"}) || len(r.inv.marks) != 1 {
		t.Fatalf("remove: %v %v %v", err, r.ev.types, r.inv.marks)
	}
	if err := rm(); !errors.Is(err, ErrNotAMember) {
		t.Errorf("second remove: %v", err)
	}
}

func TestArchiveRevokesAssignmentsAndMembers(t *testing.T) {
	r := newRig(t)
	u1, u2 := r.st.user(21, "internal"), r.st.user(22, "internal")
	g, _ := r.create(t, CreateInput{Name: "a", UserIDs: []uuid.UUID{u1, u2}})
	r.st.assigns[g.ID] = []uuid.UUID{uid(81), uid(82)}
	r.ev.types, r.inv.marks = nil, nil
	var out Group
	err := r.run(t, func(ctx context.Context, tx db.Tx) (e error) { out, e = r.svc.Archive(ctx, tx, g.ID); return })
	if err != nil || out.ArchivedAt == nil || out.MemberCount != 0 || len(r.st.assigns[g.ID]) != 0 {
		t.Fatalf("archive: %v %+v", err, out)
	}
	want := []string{"group.deleted", "role_assignment.revoked", "role_assignment.revoked", "group.member_removed", "group.member_removed"}
	if !slices.Equal(r.ev.types, want) || len(r.inv.marks) != 1 || len(r.inv.marks[0].Users) != 2 {
		t.Errorf("events %v marks %+v", r.ev.types, r.inv.marks)
	}
	if _, err := r.add(t, g.ID, u1); !errors.Is(err, ErrArchived) {
		t.Errorf("add to archived: %v", err)
	}
	r.ev.types = nil
	if err := r.run(t, func(ctx context.Context, tx db.Tx) error { _, e := r.svc.Archive(ctx, tx, g.ID); return e }); err != nil || len(r.ev.types) != 0 {
		t.Errorf("second archive: %v %v", err, r.ev.types)
	}
	// the name of an archived group is free again
	if _, err := r.create(t, CreateInput{Name: "A"}); err != nil {
		t.Errorf("reuse name: %v", err)
	}
}

func TestListPagesByKeyset(t *testing.T) {
	r := newRig(t)
	for _, n := range []string{"c", "a", "b"} {
		if _, err := r.create(t, CreateInput{Name: n}); err != nil {
			t.Fatal(err)
		}
	}
	var p Page
	list := func(in ListQuery) {
		if err := r.run(t, func(ctx context.Context, tx db.Tx) (e error) { p, e = r.svc.List(ctx, tx, in); return }); err != nil {
			t.Fatal(err)
		}
	}
	list(ListQuery{Limit: 2})
	if len(p.Nodes) != 2 || !p.HasNext || p.End == nil || p.End.SortKey != "b" {
		t.Fatalf("page 1 %+v", p)
	}
	list(ListQuery{Limit: 2, After: p.End})
	if len(p.Nodes) != 1 || p.HasNext || p.Nodes[0].Name != "c" {
		t.Errorf("page 2 %+v", p)
	}
	err := r.run(t, func(ctx context.Context, tx db.Tx) error {
		_, e := r.svc.List(ctx, tx, ListQuery{MemberType: "robot"})
		return e
	})
	if err == nil {
		t.Error("unknown member type accepted")
	}
}
