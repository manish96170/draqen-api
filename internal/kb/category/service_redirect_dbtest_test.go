//go:build dbtest

package category_test

import (
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/kb/category"
)

func TestCreateOnAFormerPathDropsItsRedirect(t *testing.T) {
	ws := wsID("reuse")
	r := newRig(t, ws)
	a := r.create(t, ws, "Alpha", nil)
	if _, err := r.svc.Update(r.ctx, actor(ws), category.UpdateInput{ID: a.ID, ExpectedVersion: 1, Slug: ptr("omega")}); err != nil {
		t.Fatal(err)
	}
	if r.redirect(t, ws, "alpha") != a.ID {
		t.Fatal("rename wrote no redirect")
	}
	n := r.create(t, ws, "Alpha", nil)
	if n.Path != "alpha" || r.redirect(t, ws, "alpha") != uuid.Nil {
		t.Fatalf("a live path wins: %q redirect %s", n.Path, r.redirect(t, ws, "alpha"))
	}
	if _, err := r.svc.Update(r.ctx, actor(ws), category.UpdateInput{ID: a.ID, ExpectedVersion: 2, Slug: ptr("zeta")}); err != nil {
		t.Fatal(err)
	}
	if r.redirect(t, ws, "omega") != a.ID {
		t.Fatal("second rename wrote no redirect")
	}
	if err := r.svc.Delete(r.ctx, actor(ws), category.DeleteInput{ID: a.ID}); err != nil {
		t.Fatal(err)
	}
	if r.redirect(t, ws, "omega") != uuid.Nil {
		t.Fatal("a deleted category keeps a redirect that points at it")
	}
}

func TestRepeatedRenamesUpsertAndSwapsMakeNoLoop(t *testing.T) {
	ws := wsID("swap")
	r := newRig(t, ws)
	a, b := r.create(t, ws, "Aaa", nil), r.create(t, ws, "Bbb", nil)
	steps := []struct {
		id  uuid.UUID
		to  string
		ver int
	}{{a.ID, "tmp", 1}, {b.ID, "aaa", 1}, {a.ID, "bbb", 2}}
	for _, s := range steps {
		if _, err := r.svc.Update(r.ctx, actor(ws), category.UpdateInput{ID: s.id, ExpectedVersion: s.ver, Slug: ptr(s.to)}); err != nil {
			t.Fatalf("rename to %s: %v", s.to, err)
		}
	}
	for _, p := range []string{"aaa", "bbb"} {
		if r.redirect(t, ws, p) != uuid.Nil {
			t.Fatalf("a redirect starts at the live path %s", p)
		}
	}
	if r.redirect(t, ws, "tmp") != a.ID {
		t.Fatal("tmp must still redirect to the category that left it")
	}
	if _, err := r.svc.Update(r.ctx, actor(ws), category.UpdateInput{ID: b.ID, ExpectedVersion: 2, Slug: ptr("ccc")}); err != nil {
		t.Fatal(err)
	}
	if _, err := r.svc.Update(r.ctx, actor(ws), category.UpdateInput{ID: b.ID, ExpectedVersion: 3, Slug: ptr("ddd")}); err != nil {
		t.Fatal(err)
	}
	if r.redirect(t, ws, "ccc") != b.ID || r.redirect(t, ws, "aaa") != b.ID {
		t.Fatal("repeated renames keep one redirect per old path")
	}
}
