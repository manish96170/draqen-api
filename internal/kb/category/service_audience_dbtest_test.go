//go:build dbtest

package category_test

import (
	"fmt"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/kb"
	"github.com/manish96170/draqen-api/internal/kb/category"
)

func (r *rig) customers(t *testing.T, ws uuid.UUID, n int) {
	t.Helper()
	r.tdb.OwnerExec(t, fmt.Sprintf(`SELECT set_config('app.workspace_id', '%s', false);
INSERT INTO customers (id, workspace_id, name, slug) SELECT gen_random_uuid(), '%s', 'c' || g, 'c' || g FROM generate_series(1, %d) g;`, ws, ws, n))
}

func (r *rig) createAs(t *testing.T, ws uuid.UUID, name string, aud kb.Audience, parent *uuid.UUID) kb.Category {
	t.Helper()
	c, err := r.svc.Create(r.ctx, actor(ws), category.CreateInput{Name: name, Audience: aud, ParentID: parent})
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func (r *rig) all(t *testing.T, ws uuid.UUID, typ string) (n int, ids map[string]bool, vis map[string]bool) {
	ids, vis = map[string]bool{}, map[string]bool{}
	for _, e := range r.envelopes(t, ws, typ) {
		n++
		vis[e.Visibility] = true
		for _, c := range e.Audience.Customers {
			ids[c] = true
		}
	}
	return n, ids, vis
}

func TestPublicChildUnderInternalParentIsStaffOnly(t *testing.T) {
	ws := wsID("eff")
	r := newRig(t, ws)
	r.customers(t, ws, 3)
	p := r.createAs(t, ws, "Staff", kb.AudienceInternal, nil)
	r.createAs(t, ws, "Kid", kb.AudiencePublic, &p.ID)
	n, ids, vis := r.all(t, ws, "kb_category.created")
	if n != 2 || len(ids) != 0 || vis["customer"] {
		t.Fatalf("events %d customers %d visibility %v: the effective audience is internal", n, len(ids), vis)
	}
}

func TestMoveOutOfInternalParentNotifiesCustomers(t *testing.T) {
	ws := wsID("effmove")
	r := newRig(t, ws)
	r.customers(t, ws, 3)
	p := r.createAs(t, ws, "Staff", kb.AudienceInternal, nil)
	k := r.createAs(t, ws, "Kid", kb.AudiencePublic, &p.ID)
	if _, err := r.svc.Move(r.ctx, actor(ws), category.MoveInput{ID: k.ID, Parent: category.Some[*uuid.UUID](nil)}); err != nil {
		t.Fatal(err)
	}
	_, ids, vis := r.all(t, ws, "kb_category.updated")
	if len(ids) != 3 || !vis["customer"] {
		t.Fatalf("customers that gain access must be told: %d %v", len(ids), vis)
	}
}

func TestNarrowingAnAncestorInvalidatesDescendants(t *testing.T) {
	ws := wsID("effnarrow")
	r := newRig(t, ws)
	r.customers(t, ws, 3)
	p := r.create(t, ws, "Open", nil)
	k := r.create(t, ws, "Kid", &p.ID)
	g := r.create(t, ws, "Grand", &k.ID)
	in := kb.AudienceInternal
	if _, err := r.svc.Update(r.ctx, actor(ws), category.UpdateInput{ID: p.ID, ExpectedVersion: 1, Audience: &in}); err != nil {
		t.Fatal(err)
	}
	n, ids, _ := r.all(t, ws, "kb_category.updated")
	if n != 3 || len(ids) != 3 {
		t.Fatalf("updated events %d (want the category, its child %s and grandchild %s), customers %d", n, k.ID, g.ID, len(ids))
	}
}

func TestLargeAudienceIsChunkedNotTruncated(t *testing.T) {
	ws := wsID("big")
	r := newRig(t, ws)
	r.customers(t, ws, 5600)
	r.create(t, ws, "Everyone", nil)
	n, ids, _ := r.all(t, ws, "kb_category.created")
	if n != 6 || len(ids) != 5600 {
		t.Fatalf("events %d customers %d, want 6 chunks and every customer", n, len(ids))
	}
}
