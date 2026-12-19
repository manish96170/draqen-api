//go:build dbtest

package article_test

import (
	"testing"

	"github.com/manish96170/draqen-api/internal/kb"
	"github.com/manish96170/draqen-api/internal/kb/article"
)

func TestDeleteUnpublishesAndRestoreReturnsADraft(t *testing.T) {
	ws := uid("del")
	r := newRig(t, ws)
	cat := r.cat(t, ws, "Pub", kb.AudiencePublic, nil)
	a := r.create(t, ws, article.CreateInput{Title: "Gone", Audience: kb.AudiencePublic, CategoryID: &cat.ID})
	r.publish(t, ws, a.ID)
	if err := r.svc.Delete(r.ctx, internal(ws), article.DeleteInput{ID: a.ID, ExpectedVersion: 1}); err != nil {
		t.Fatal(err)
	}
	if n := r.ownerInt(t, ws, `SELECT count(*) FROM kb_articles WHERE id = $1 AND deleted_at IS NOT NULL AND status = 'draft'`, a.ID); n != 1 {
		t.Fatal("soft delete must leave a draft with deleted_at")
	}
	for _, typ := range []string{"kb_article.deleted", "kb_article.unpublished"} {
		if n := r.ownerInt(t, ws, `SELECT count(*) FROM outbox WHERE workspace_id = $1 AND type = '`+typ+`'`, ws); n != 1 {
			t.Fatalf("%s events %d", typ, n)
		}
	}
	if err := r.svc.Delete(r.ctx, internal(ws), article.DeleteInput{ID: a.ID, ExpectedVersion: 2}); code(err) != "not_found" {
		t.Fatalf("second delete: %v", err)
	}
	out, err := r.svc.Restore(r.ctx, internal(ws), article.RestoreInput{ID: a.ID, ExpectedVersion: 2})
	if err != nil || out.Status != kb.StatusDraft || out.DeletedAt != nil || out.Slug != a.Slug {
		t.Fatalf("restore: %+v %v", out, err)
	}
	if _, err = r.svc.Restore(r.ctx, internal(ws), article.RestoreInput{ID: a.ID, ExpectedVersion: 2}); code(err) != "not_found" {
		t.Fatalf("restoring a live article: %v", err)
	}
}

func TestRestoreOfAnArchivedArticleReturnsArchived(t *testing.T) {
	ws := uid("delarch")
	r := newRig(t, ws)
	a := r.create(t, ws, article.CreateInput{Title: "Old"})
	r.owner(t, ws, `UPDATE kb_articles SET status = 'archived', archived_at = now() WHERE id = '`+a.ID.String()+`'`)
	if err := r.svc.Delete(r.ctx, internal(ws), article.DeleteInput{ID: a.ID, ExpectedVersion: 1}); err != nil {
		t.Fatal(err)
	}
	if out, err := r.svc.Restore(r.ctx, internal(ws), article.RestoreInput{ID: a.ID, ExpectedVersion: 2}); err != nil || out.Status != kb.StatusArchived {
		t.Fatalf("restore archived: %+v %v", out, err)
	}
}

func TestRestoreWithATakenSlugIs409AndANewSlugWorks(t *testing.T) {
	ws := uid("restoreslug")
	r := newRig(t, ws)
	a := r.create(t, ws, article.CreateInput{Title: "Same", Slug: "same"})
	if err := r.svc.Delete(r.ctx, internal(ws), article.DeleteInput{ID: a.ID, ExpectedVersion: 1}); err != nil {
		t.Fatal(err)
	}
	r.create(t, ws, article.CreateInput{Title: "Same", Slug: "same"})
	if _, err := r.svc.Restore(r.ctx, internal(ws), article.RestoreInput{ID: a.ID, ExpectedVersion: 2}); code(err) != kb.CodeSlugTaken {
		t.Fatalf("taken slug: %v", err)
	}
	out, err := r.svc.Restore(r.ctx, internal(ws), article.RestoreInput{ID: a.ID, Slug: "same-again", ExpectedVersion: 2})
	if err != nil || out.Slug != "same-again" {
		t.Fatalf("new slug: %+v %v", out, err)
	}
}

func TestDeleteAndRestoreNeedKbDeleteAndTheTrashWindow(t *testing.T) {
	ws := uid("delperm")
	r := newRig(t, ws)
	a := r.create(t, ws, article.CreateInput{Title: "Perm"})
	r.auth.DenyAtoms("kb.delete")
	if err := r.svc.Delete(r.ctx, internal(ws), article.DeleteInput{ID: a.ID, ExpectedVersion: 1}); code(err) != "forbidden" {
		t.Fatalf("without kb.delete: %v", err)
	}
	r.auth.DenyAtoms()
	other := newRig(t, uid("delperm2"))
	b := other.create(t, uid("delperm2"), article.CreateInput{Title: "Old"})
	if err := other.svc.Delete(other.ctx, internal(uid("delperm2")), article.DeleteInput{ID: b.ID, ExpectedVersion: 1}); err != nil {
		t.Fatal(err)
	}
	other.owner(t, uid("delperm2"), `UPDATE kb_articles SET deleted_at = now() - interval '91 days' WHERE id = '`+b.ID.String()+`'`)
	if _, err := other.svc.Restore(other.ctx, internal(uid("delperm2")), article.RestoreInput{ID: b.ID, ExpectedVersion: 2}); code(err) != "not_found" {
		t.Fatalf("restore after 90 days: %v", err)
	}
}
