package groups

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

func TestJoinNeedsEscalationCoverWhenGroupHoldsRoles(t *testing.T) {
	r := newRig(t)
	u := r.st.user(21, "internal")
	g, _ := r.create(t, CreateInput{Name: "a"})
	if _, err := r.add(t, g.ID, u); err != nil || r.gc.calls != 0 {
		t.Fatalf("group without assignments: %v calls %d", err, r.gc.calls)
	}
	r.st.assigns[g.ID] = []uuid.UUID{uid(81)}
	u2 := r.st.user(22, "internal")
	r.gc.deny = true
	if _, err := r.add(t, g.ID, u2); !errors.Is(err, ErrEscalationForbidden) || len(r.st.members[g.ID]) != 1 {
		t.Fatalf("uncovered role: %v members %v", err, r.st.members[g.ID])
	}
	r.gc.deny = false
	if _, err := r.add(t, g.ID, u2); err != nil || len(r.st.members[g.ID]) != 2 {
		t.Errorf("covered role: %v", err)
	}
}

func TestDefaultCheckerFailsClosed(t *testing.T) {
	r := newRig(t)
	r.svc.grants = DenyGrants{}
	u := r.st.user(21, "internal")
	g, _ := r.create(t, CreateInput{Name: "a"})
	r.st.assigns[g.ID] = []uuid.UUID{uid(81)}
	if _, err := r.add(t, g.ID, u); !errors.Is(err, ErrEscalationForbidden) {
		t.Errorf("default checker: %v", err)
	}
}

func TestSourceGroupsRefuseArchiveAndUpdate(t *testing.T) {
	r := newRig(t)
	g := Group{ID: uid(60), WorkspaceID: wsA, Name: "idp", MemberType: "internal", Source: "scim", Version: 1}
	r.st.groups[g.ID] = &g
	n := "x"
	err := r.run(t, func(ctx context.Context, tx db.Tx) error { _, e := r.svc.Archive(ctx, tx, g.ID); return e })
	if !errors.Is(err, ErrSourceReadonly) {
		t.Errorf("archive: %v", err)
	}
	err = r.run(t, func(ctx context.Context, tx db.Tx) error {
		_, e := r.svc.Update(ctx, tx, g.ID, UpdateInput{ExpectedVersion: 1, Name: &n})
		return e
	})
	if !errors.Is(err, ErrSourceReadonly) || g.ArchivedAt != nil || r.st.groups[g.ID].Name != "idp" {
		t.Errorf("update: %v", err)
	}
}
