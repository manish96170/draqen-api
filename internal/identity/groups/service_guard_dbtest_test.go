//go:build dbtest

package groups_test

import (
	"context"
	"errors"
	"testing"

	"github.com/manish96170/draqen-api/internal/identity/groups"
	"github.com/manish96170/draqen-api/internal/platform/db"
)

func TestJoinOfAGroupWithRolesNeedsEscalationCover(t *testing.T) {
	r := newRig(t, "escal")
	g, err := r.create(groups.CreateInput{Name: "Powerful"})
	if err != nil {
		t.Fatal(err)
	}
	ws, role := r.ws.String(), md5ID(r.ws, "r_int").String()
	r.tdb.OwnerExec(t, "SELECT set_config('app.workspace_id', '"+ws+"', false);\n"+
		"INSERT INTO role_assignments (id, workspace_id, subject_type, group_id, subject_member_type, role_id) VALUES ('"+id("e1").String()+"', '"+ws+"', 'group', '"+g.ID.String()+"', 'internal', '"+role+"');")
	r.gc.deny = true
	if _, err := r.add(g.ID, r.user("dev1")); !errors.Is(err, groups.ErrEscalationForbidden) {
		t.Fatalf("actor without the role's atoms: %v", err)
	}
	if n := r.count(t, qMembers, g.ID); n != 0 {
		t.Fatalf("%d members after a refused join", n)
	}
	r.gc.deny = false
	if out, err := r.add(g.ID, r.user("dev1")); err != nil || out.MemberCount != 1 {
		t.Errorf("actor with the atoms: %v %+v", err, out)
	}
}

func TestSourceGroupCannotBeArchivedOrRenamed(t *testing.T) {
	r := newRig(t, "srcarch")
	gid := id("idp-group")
	r.tdb.OwnerExec(t, "SELECT set_config('app.workspace_id', '"+r.ws.String()+"', false);\n"+
		"INSERT INTO groups (id, workspace_id, name, source, external_id) VALUES ('"+gid.String()+"', '"+r.ws.String()+"', 'idp', 'oidc', 'ext-2');")
	n := "renamed"
	err := r.run(func(ctx context.Context, tx db.Tx) error { _, e := r.svc.Archive(ctx, tx, gid); return e })
	if !errors.Is(err, groups.ErrSourceReadonly) {
		t.Errorf("archive: %v", err)
	}
	err = r.run(func(ctx context.Context, tx db.Tx) error {
		_, e := r.svc.Update(ctx, tx, gid, groups.UpdateInput{ExpectedVersion: 1, Name: &n})
		return e
	})
	if !errors.Is(err, groups.ErrSourceReadonly) {
		t.Errorf("update: %v", err)
	}
}
