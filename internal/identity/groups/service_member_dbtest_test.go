//go:build dbtest

package groups_test

import (
	"context"
	"errors"
	"sync"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/identity/groups"
	"github.com/manish96170/draqen-api/internal/platform/db"
)

func TestHomogeneousMemberTypeOnTheRealStore(t *testing.T) {
	r := newRig(t, "homog")
	g, err := r.create(groups.CreateInput{Name: "Staff"})
	if err != nil {
		t.Fatal(err)
	}
	for _, tag := range []string{"cus", "gst"} {
		if _, err := r.add(g.ID, r.user("dev1"), r.user(tag)); !errors.Is(err, groups.ErrMemberTypeMismatch) {
			t.Errorf("%s joins an internal group: %v", tag, err)
		}
	}
	if _, err := r.add(g.ID, r.user("out")); !errors.Is(err, groups.ErrMemberNotFound) {
		t.Errorf("user without membership: %v", err)
	}
	if n := r.count(t, qMembers, g.ID); n != 0 {
		t.Fatalf("%d members after refused batches, want none (all or nothing)", n)
	}
	cg, err := r.create(groups.CreateInput{Name: "Clients", MemberType: "customer", UserIDs: []uuid.UUID{r.user("cus")}})
	if err != nil || cg.MemberCount != 1 {
		t.Fatalf("customer group: %v %+v", err, cg)
	}
	if _, err := r.add(cg.ID, r.user("dev1")); !errors.Is(err, groups.ErrMemberTypeMismatch) {
		t.Errorf("internal user joins a customer group: %v", err)
	}
}

func TestSourceGroupMembershipIsReadonlyOnTheRealStore(t *testing.T) {
	r := newRig(t, "source")
	gid := id("source-group")
	r.tdb.OwnerExec(t, "SELECT set_config('app.workspace_id', '"+r.ws.String()+"', false);\n"+
		"INSERT INTO groups (id, workspace_id, name, source, external_id) VALUES ('"+gid.String()+"', '"+r.ws.String()+"', 'idp', 'scim', 'ext-1');\n"+
		"INSERT INTO group_members (workspace_id, group_id, user_id, member_type, source) VALUES ('"+r.ws.String()+"', '"+gid.String()+"', '"+r.user("dev1").String()+"', 'internal', 'sync');")
	if _, err := r.add(gid, r.user("dev2")); !errors.Is(err, groups.ErrSourceReadonly) {
		t.Errorf("add to scim group: %v", err)
	}
	err := r.run(func(ctx context.Context, tx db.Tx) error {
		_, e := r.svc.RemoveMember(ctx, tx, gid, r.user("dev1"))
		return e
	})
	if !errors.Is(err, groups.ErrSourceReadonly) {
		t.Errorf("remove from scim group: %v", err)
	}
	if n := r.count(t, qMembers, gid); n != 1 {
		t.Errorf("%d members, want the untouched 1", n)
	}
	if n := r.count(t, qInvalidated); n != 0 {
		t.Errorf("%d invalidations after refused writes", n)
	}
}

func TestRemoveMemberOnTheRealStore(t *testing.T) {
	r := newRig(t, "remove")
	g, err := r.create(groups.CreateInput{Name: "G", UserIDs: []uuid.UUID{r.user("dev1")}})
	if err != nil {
		t.Fatal(err)
	}
	rm := func() error {
		return r.run(func(ctx context.Context, tx db.Tx) error {
			_, e := r.svc.RemoveMember(ctx, tx, g.ID, r.user("dev1"))
			return e
		})
	}
	if err := rm(); err != nil {
		t.Fatal(err)
	}
	if err := rm(); !errors.Is(err, groups.ErrNotAMember) {
		t.Errorf("second remove: %v", err)
	}
	if r.count(t, qMembers, g.ID) != 0 || r.count(t, qOfType, "group.member_removed") != 1 {
		t.Error("membership or event count after remove")
	}
}

func TestConcurrentMemberAdds(t *testing.T) {
	r := newRig(t, "conc")
	g, err := r.create(groups.CreateInput{Name: "G"})
	if err != nil {
		t.Fatal(err)
	}
	inv := r.count(t, qInvalidated)
	const n = 8
	var wg sync.WaitGroup
	errs := make(chan error, n)
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			users := []uuid.UUID{r.user("dev1"), r.user("dev2")}
			if i%2 == 1 {
				users[0], users[1] = users[1], users[0]
			}
			_, e := r.add(g.ID, users...)
			errs <- e
		}(i)
	}
	wg.Wait()
	close(errs)
	for e := range errs {
		if e != nil {
			t.Fatal(e)
		}
	}
	if m := r.count(t, qMembers, g.ID); m != 2 {
		t.Errorf("%d members after %d concurrent adds of the same two users, want 2", m, n)
	}
	if got := r.count(t, qOfType, "group.member_added"); got != 2 {
		t.Errorf("%d group.member_added events, want 2 (only the writer that inserted a row emits)", got)
	}
	if got := r.count(t, qInvalidated) - inv; got != 1 {
		t.Errorf("%d invalidations from %d adds of which one changed anything, want 1", got, n)
	}
}
