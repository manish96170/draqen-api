//go:build dbtest

package article_test

import (
	"testing"

	"github.com/manish96170/draqen-api/internal/kb/article"
	"github.com/manish96170/draqen-api/internal/platform/authz"
)

// A deleted article is not readable through getKbArticle, so the restore 409 body is narrower than GET: only an author of the article or a
// reviewer who also passes the GET permission check receives the authoring view; every other actor gets a plain conflict.
func TestStaleRestoreConflictBodyFollowsTheRestoreReadGate(t *testing.T) {
	ps := personas()
	ps["admin"] = append(append([]authz.Cell{}, cellsAuthor...), append(cellsDeleter, cell(article.AtomPublish))...)
	r, ws := realRig(t, "realrestore", ps)
	a, _ := r.svc.Create(r.ctx, as(ws, "admin"), article.CreateInput{Title: "Trashed"})
	if err := r.svc.Delete(r.ctx, as(ws, "admin"), article.DeleteInput{ID: a.ID, ExpectedVersion: 1}); err != nil {
		t.Fatal(err)
	}
	_, err := r.svc.Restore(r.ctx, as(ws, "del"), article.RestoreInput{ID: a.ID, ExpectedVersion: 1})
	ae := asAppErr(err)
	if ae == nil || ae.Code != "conflict" || ae.Extensions["current"] != nil {
		t.Fatalf("a stale restore by a holder who cannot read must be a plain conflict: %+v", ae)
	}
	_, err = r.svc.Restore(r.ctx, as(ws, "admin"), article.RestoreInput{ID: a.ID, ExpectedVersion: 1})
	ae = asAppErr(err)
	if ae == nil || ae.Code != "conflict" || ae.Extensions["current"] == nil {
		t.Fatalf("a stale restore by an author gets the current article: %+v", ae)
	}
	ps["readdel"] = append(append([]authz.Cell{}, cellsReader...), cellsDeleter...)
	r2, ws2 := realRig(t, "realrestore2", ps)
	b, _ := r2.svc.Create(r2.ctx, as(ws2, "admin"), article.CreateInput{Title: "Trashed too"})
	if err = r2.svc.Delete(r2.ctx, as(ws2, "admin"), article.DeleteInput{ID: b.ID, ExpectedVersion: 1}); err != nil {
		t.Fatal(err)
	}
	_, err = r2.svc.Restore(r2.ctx, as(ws2, "readdel"), article.RestoreInput{ID: b.ID, ExpectedVersion: 1})
	if ae = asAppErr(err); ae == nil || ae.Code != "conflict" || ae.Extensions["current"] != nil {
		t.Fatalf("a reader who may delete cannot read a deleted article: plain conflict, got %+v", ae)
	}
}
