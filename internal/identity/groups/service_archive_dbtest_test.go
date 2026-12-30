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

func TestArchiveRevokesAssignmentsAndMembershipsInOneTransaction(t *testing.T) {
	r := newRig(t, "archive")
	g, err := r.create(groups.CreateInput{Name: "Doomed", UserIDs: []uuid.UUID{r.user("dev1"), r.user("dev2")}})
	if err != nil {
		t.Fatal(err)
	}
	ws, gid, role := r.ws.String(), g.ID.String(), md5ID(r.ws, "r_int").String()
	r.tdb.OwnerExec(t, "SELECT set_config('app.workspace_id', '"+ws+"', false);\n"+
		"INSERT INTO role_assignments (id, workspace_id, subject_type, group_id, subject_member_type, role_id) VALUES ('"+id("a1").String()+"', '"+ws+"', 'group', '"+gid+"', 'internal', '"+role+"');\n"+
		"INSERT INTO role_assignments (id, workspace_id, subject_type, group_id, subject_member_type, role_id, scope_type, scope_id) VALUES ('"+id("a2").String()+"', '"+ws+"', 'group', '"+gid+"', 'internal', '"+role+"', 'label', '"+id("lbl").String()+"');")
	before := [3]int{r.count(t, qRolesEpoch), r.count(t, qInvalidated), r.count(t, qMemberEpoch)}
	var out groups.Group
	if err := r.run(func(ctx context.Context, tx db.Tx) (e error) { out, e = r.svc.Archive(ctx, tx, g.ID); return }); err != nil {
		t.Fatal(err)
	}
	if out.ArchivedAt == nil || out.MemberCount != 0 || out.Version != g.Version+1 {
		t.Errorf("archived group %+v", out)
	}
	if r.count(t, qLive, g.ID) != 0 || r.count(t, qMembers, g.ID) != 0 {
		t.Error("assignments or members survive the archive")
	}
	if n := r.count(t, `SELECT count(*) FROM role_assignments WHERE workspace_id = $1 AND group_id = $2 AND revoked_at IS NOT NULL AND revoked_by_id = $3`, g.ID, r.adm); n != 2 {
		t.Errorf("%d revoked rows carry the actor, want 2", n)
	}
	after := [3]int{r.count(t, qRolesEpoch), r.count(t, qInvalidated), r.count(t, qMemberEpoch)}
	if after[0]-before[0] != 1 || after[1]-before[1] != 1 || after[2]-before[2] != 2 {
		t.Errorf("roles epoch +%d, authz.invalidated +%d, member epochs +%d: want +1, +1 and +2 (two users, one bump each)", after[0]-before[0], after[1]-before[1], after[2]-before[2])
	}
	if r.count(t, qOfType, "group.deleted") != 1 || r.count(t, qOfType, "role_assignment.revoked") != 2 || r.count(t, qOfType, "group.member_removed") != 2 {
		t.Error("archive event counts")
	}
	if err := r.run(func(ctx context.Context, tx db.Tx) error { _, e := r.svc.Archive(ctx, tx, g.ID); return e }); err != nil {
		t.Errorf("second archive: %v", err)
	}
	if _, err := r.add(g.ID, r.user("dev1")); !errors.Is(err, groups.ErrArchived) {
		t.Errorf("add to an archived group: %v", err)
	}
	if _, err := r.create(groups.CreateInput{Name: "doomed"}); err != nil {
		t.Errorf("the name of an archived group is free: %v", err)
	}
}

func TestOneBumpAndOneEventPerTransaction(t *testing.T) {
	r := newRig(t, "bump")
	// the seed script already raised epochs (roles and members are inserted under the bump triggers), so every check is a delta from a baseline read here
	roles, inv, subj := r.count(t, qRolesEpoch), r.count(t, qInvalidated), r.count(t, qMemberEpoch)
	g, err := r.create(groups.CreateInput{Name: "G"})
	if err != nil {
		t.Fatal(err)
	}
	if d := [3]int{r.count(t, qRolesEpoch) - roles, r.count(t, qInvalidated) - inv, r.count(t, qMemberEpoch) - subj}; d != [3]int{1, 1, 0} {
		t.Fatalf("create: deltas %v, want [1 1 0]", d)
	}
	roles, inv, subj = r.count(t, qRolesEpoch), r.count(t, qInvalidated), r.count(t, qMemberEpoch)
	if _, err := r.add(g.ID, r.user("dev1"), r.user("dev2")); err != nil {
		t.Fatal(err)
	}
	if d := [3]int{r.count(t, qRolesEpoch) - roles, r.count(t, qInvalidated) - inv, r.count(t, qMemberEpoch) - subj}; d != [3]int{0, 1, 2} {
		t.Errorf("add of two users: deltas %v, want [0 1 2] (member scope raises no roles epoch)", d)
	}
	roles, inv, subj = r.count(t, qRolesEpoch), r.count(t, qInvalidated), r.count(t, qMemberEpoch)
	n := "renamed"
	if err := r.run(func(ctx context.Context, tx db.Tx) error {
		_, e := r.svc.Update(ctx, tx, g.ID, groups.UpdateInput{ExpectedVersion: 1, Name: &n})
		return e
	}); err != nil {
		t.Fatal(err)
	}
	if d := [3]int{r.count(t, qRolesEpoch) - roles, r.count(t, qInvalidated) - inv, r.count(t, qMemberEpoch) - subj}; d != [3]int{1, 1, 0} {
		t.Errorf("update: deltas %v, want [1 1 0]", d)
	}
	roles, inv = r.count(t, qRolesEpoch), r.count(t, qInvalidated)
	if _, err := r.add(g.ID, r.user("dev1")); err != nil {
		t.Fatal(err)
	}
	if r.count(t, qRolesEpoch) != roles || r.count(t, qInvalidated) != inv {
		t.Error("an add that changes nothing bumped or emitted")
	}
	err = r.run(func(ctx context.Context, tx db.Tx) error {
		if _, e := r.svc.AddMembers(ctx, tx, g.ID, []uuid.UUID{r.user("dev1")}); e != nil {
			return e
		}
		return errors.New("boom")
	})
	if err == nil || r.count(t, qInvalidated) != inv {
		t.Error("a rolled back transaction left an invalidation")
	}
}
