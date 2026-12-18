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

func (r *rig) summary(t *testing.T, ws uuid.UUID, typ string) (n int, anyBefore, anyAfter, customerVis bool) {
	t.Helper()
	for _, e := range r.envelopes(t, ws, typ) {
		n++
		anyBefore = anyBefore || e.Payload.Before
		anyAfter = anyAfter || e.Payload.After
		customerVis = customerVis || e.Visibility == "customer"
	}
	return
}

func TestPublicChildUnderInternalParentIsStaffOnly(t *testing.T) {
	ws := wsID("eff")
	r := newRig(t, ws)
	p := r.createAs(t, ws, "Staff", kb.AudienceInternal, nil)
	r.createAs(t, ws, "Kid", kb.AudiencePublic, &p.ID)
	n, _, after, vis := r.summary(t, ws, "kb_category.created")
	if n != 2 || after || vis {
		t.Fatalf("events %d customer-visible %v/%v: the effective audience is internal", n, after, vis)
	}
}

func TestArchivedAncestorHidesTheChildFromCustomers(t *testing.T) {
	ws := wsID("effarch")
	r := newRig(t, ws)
	p := r.create(t, ws, "Open", nil)
	r.tdb.OwnerExec(t, "SELECT set_config('app.workspace_id', '"+ws.String()+"', false); UPDATE kb_categories SET archived_at = now() WHERE id = '"+p.ID.String()+"';")
	r.createAs(t, ws, "Kid", kb.AudiencePublic, &p.ID)
	evs := r.envelopes(t, ws, "kb_category.created")
	if last := evs[len(evs)-1]; last.Payload.After || last.Payload.Effective != "internal" || last.Visibility != "internal" {
		t.Fatalf("a category below an archived one is internal, as the visibility predicate reads it: %+v", last)
	}
}

func TestMoveOutOfInternalParentSaysCustomersGainAccess(t *testing.T) {
	ws := wsID("effmove")
	r := newRig(t, ws)
	p := r.createAs(t, ws, "Staff", kb.AudienceInternal, nil)
	k := r.createAs(t, ws, "Kid", kb.AudiencePublic, &p.ID)
	if _, err := r.svc.Move(r.ctx, actor(ws), category.MoveInput{ID: k.ID, Parent: category.Some[*uuid.UUID](nil)}); err != nil {
		t.Fatal(err)
	}
	if _, before, after, vis := r.summary(t, ws, "kb_category.updated"); before || !after || !vis {
		t.Fatalf("before %v after %v visibility %v", before, after, vis)
	}
}

func TestNarrowingAnAncestorInvalidatesDescendantsWithDistinctKeys(t *testing.T) {
	ws := wsID("effnarrow")
	r := newRig(t, ws)
	p := r.create(t, ws, "Open", nil)
	r.create(t, ws, "Kid", &p.ID)
	toInternal, toPublic := kb.AudienceInternal, kb.AudiencePublic
	for i, a := range []*kb.Audience{&toInternal, &toPublic, &toInternal} {
		if _, err := r.svc.Update(r.ctx, actor(ws), category.UpdateInput{ID: p.ID, ExpectedVersion: i + 1, Audience: a}); err != nil {
			t.Fatal(err)
		}
	}
	cn := r.tdb.OwnerConn(t)
	if _, err := cn.Exec(bg, `SELECT set_config('app.workspace_id', $1, false)`, ws.String()); err != nil {
		t.Fatal(err)
	}
	var n, d int
	if err := cn.QueryRow(bg, `SELECT count(*), count(DISTINCT idempotency_key) FROM outbox WHERE workspace_id = $1 AND type = 'kb_category.updated'`, ws).Scan(&n, &d); err != nil {
		t.Fatal(err)
	}
	if n != 6 || d != 6 {
		t.Fatalf("updated events %d, distinct idempotency keys %d: three audience changes of the parent must give the child three distinct events", n, d)
	}
}
