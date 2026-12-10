//go:build dbtest

package authzcache_test

import (
	"context"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/authz"
	"github.com/manish96170/draqen-api/internal/platform/db"
)

func (r *rig) actor(t testing.TB, ws uuid.UUID, tag string) *authz.ActorSnapshot {
	t.Helper()
	var s *authz.ActorSnapshot
	r.read(t, ws, idOf(ws, tag), func(ctx context.Context, q db.Querier) {
		var err error
		if s, err = r.l.Actor(ctx, q, ws, idOf(ws, tag)); err != nil {
			t.Fatal(err)
		}
	})
	return s
}

func (r *rig) workspace(t testing.TB, ws uuid.UUID) *authz.WorkspaceSnapshot {
	t.Helper()
	var s *authz.WorkspaceSnapshot
	r.read(t, ws, idOf(ws, "own"), func(ctx context.Context, q db.Querier) {
		var err error
		if s, err = r.l.Workspace(ctx, q, ws); err != nil {
			t.Fatal(err)
		}
	})
	return s
}

func TestOwnerIsFlaggedAdminIsNot(t *testing.T) {
	r := newRig(t, nil)
	for _, c := range []struct {
		tag   string
		owner bool
	}{{"own", true}, {"adm", false}, {"dev", false}, {"grp", false}} {
		s := r.actor(t, wsA, c.tag)
		if s.IsOwner != c.owner || s.Status != "active" || s.UserStatus != "active" || s.MemberType != "internal" {
			t.Errorf("%s: %+v", c.tag, s)
		}
		if s.Epochs.Roles == 0 || s.Epochs.Subject == 0 {
			t.Errorf("%s: epochs %+v come from authz_epochs and are never zero for a seeded member", c.tag, s.Epochs)
		}
	}
	if s := r.actor(t, wsA, "own"); s.BaseRoleID != idOf(wsA, "r_owner") {
		t.Errorf("base role %v", s.BaseRoleID)
	}
}

func TestExpiredAssignmentsAreLeftOut(t *testing.T) {
	r := newRig(t, nil)
	s := r.actor(t, wsA, "exp")
	if len(s.Assignments) != 1 || s.Assignments[0].ID != idOf(wsA, "a_live") || s.Assignments[0].ExpiresAt == nil {
		t.Errorf("assignments %+v: only the unexpired one belongs in the snapshot", s.Assignments)
	}
}

func TestSuspendedMemberGetsADenySnapshot(t *testing.T) {
	r := newRig(t, nil)
	s := r.actor(t, wsA, "sus")
	if s.Status != "suspended" || s.IsOwner || len(s.Assignments) != 0 || len(s.GroupIDs) != 0 || s.BaseRoleID != uuid.Nil {
		t.Errorf("%+v", s)
	}
	if s := r.actor(t, wsA, "out"); s.Status != "removed" || len(s.Assignments) != 0 {
		t.Errorf("a user without membership: %+v", s)
	}
}

func TestGroupGrantsAreIncludedArchivedGroupsAreNot(t *testing.T) {
	r := newRig(t, nil)
	s := r.actor(t, wsA, "grp")
	if len(s.GroupIDs) != 1 || s.GroupIDs[0] != idOf(wsA, "g1") {
		t.Errorf("groups %v", s.GroupIDs)
	}
	if len(s.Assignments) != 1 || s.Assignments[0].GroupID != idOf(wsA, "g1") || s.Assignments[0].RoleID != idOf(wsA, "r_qa") {
		t.Errorf("assignments %+v: the live group assignment only, not the archived group's", s.Assignments)
	}
}

func TestCustomerKeepsItsMemberType(t *testing.T) {
	r := newRig(t, nil)
	if s := r.actor(t, wsA, "cus"); s.MemberType != "customer" || s.IsOwner || s.BaseRoleID != idOf(wsA, "r_cust") {
		t.Errorf("%+v", s)
	}
}

func TestWorkspaceSnapshotHasRolesCellsAndConditions(t *testing.T) {
	r := newRig(t, nil)
	s := r.workspace(t, wsA)
	if s.WorkspaceID != wsA || s.Status != "active" || s.RolesEpoch == 0 || len(s.Roles) != 5 {
		t.Fatalf("%+v", s)
	}
	cells := map[uuid.UUID]int{}
	var qa authz.Role
	for _, ro := range s.Roles {
		cells[ro.ID] = len(ro.Cells)
		if ro.ID == idOf(wsA, "r_qa") {
			qa = ro
		}
	}
	if cells[idOf(wsA, "r_owner")] != 3 || cells[idOf(wsA, "r_dev")] != 1 || len(qa.Cells) != 2 || qa.MemberType != "internal" {
		t.Errorf("cells per role %v", cells)
	}
	var cond []authz.Cond
	for _, c := range qa.Cells {
		if c.Atom == "comment.create.internal" {
			cond = c.Conds
		}
	}
	if len(cond) != 1 || cond[0].Op != "own_only" {
		t.Errorf("condition %+v", cond)
	}
}

func TestSnapshotsNeverCarryAnotherWorkspace(t *testing.T) {
	r := newRig(t, nil)
	a, b := r.workspace(t, wsA), r.workspace(t, wsB)
	other := map[uuid.UUID]bool{}
	for _, ro := range b.Roles {
		other[ro.ID] = true
		for _, c := range ro.Cells {
			other[c.ID] = true
		}
	}
	for _, ro := range a.Roles {
		if other[ro.ID] {
			t.Errorf("role %v of B in the snapshot of A", ro.ID)
		}
		for _, c := range ro.Cells {
			if other[c.ID] {
				t.Errorf("cell %v of B in the snapshot of A", c.ID)
			}
		}
	}
	if a.WorkspaceID != wsA || b.WorkspaceID != wsB {
		t.Error("workspace ids")
	}
	s := r.actor(t, wsA, "own")
	if s.WorkspaceID != wsA || s.BaseRoleID != idOf(wsA, "r_owner") {
		t.Errorf("%+v", s)
	}
}
