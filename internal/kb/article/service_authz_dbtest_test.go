//go:build dbtest

package article_test

import (
	"testing"

	"github.com/manish96170/draqen-api/internal/kb"
	"github.com/manish96170/draqen-api/internal/kb/article"
	"github.com/manish96170/draqen-api/internal/platform/authz"
)

func personas() map[string][]authz.Cell {
	return map[string][]authz.Cell{"author1": cellsAuthor, "author2": cellsAuthor, "pub": cellsPublisher, "del": cellsDeleter, "reader": cellsReader,
		"cust1": cellsCustomer, "catmgr": cellsCatMgr}
}

// P1-3: the REAL authorizer. kb.author is own_only (owner or creator), kb.publish does not grant editing, create needs kb.author.
func TestRealAuthorizerOwnOnlyDecidesWhoMayCreateAndEdit(t *testing.T) {
	r, ws := realRig(t, "realauthz", personas())
	a, err := r.svc.Create(r.ctx, as(ws, "author1"), article.CreateInput{Title: "Mine"})
	if err != nil {
		t.Fatalf("an author may create: %v", err)
	}
	if _, err = r.svc.Create(r.ctx, as(ws, "pub"), article.CreateInput{Title: "By publisher"}); code(err) != "forbidden" {
		t.Fatalf("kb.publish alone must not create: %v", err)
	}
	if _, err = r.svc.Update(r.ctx, as(ws, "author2"), article.UpdateInput{ID: a.ID, ExpectedVersion: 1, Title: ptr("Theirs")}); code(err) != "forbidden" {
		t.Fatalf("another author edits an article they neither created nor own: %v", err)
	}
	if _, err = r.svc.Update(r.ctx, as(ws, "pub"), article.UpdateInput{ID: a.ID, ExpectedVersion: 1, Title: ptr("Publisher edit")}); code(err) != "forbidden" {
		t.Fatalf("kb.publish alone must not edit content: %v", err)
	}
	b, err := r.svc.Update(r.ctx, as(ws, "author1"), article.UpdateInput{ID: a.ID, ExpectedVersion: 1, Title: ptr("Edited"), Owner: article.Some(ptr(as(ws, "author2").UserID))})
	if err != nil {
		t.Fatalf("the creator edits: %v", err)
	}
	if _, err = r.svc.Update(r.ctx, as(ws, "author2"), article.UpdateInput{ID: a.ID, ExpectedVersion: b.Version, Title: ptr("Now the owner")}); err != nil {
		t.Fatalf("the owner edits: %v", err)
	}
}

func TestPublishHolderMayChangeTheAudienceOfAPublishedArticleOnly(t *testing.T) {
	r, ws := realRig(t, "realpub", personas())
	cat, err := r.cats.Create(r.ctx, as(ws, "catmgr"), catInput("Open", kb.AudiencePublic))
	if err != nil {
		t.Fatal(err)
	}
	a, err := r.svc.Create(r.ctx, as(ws, "author1"), article.CreateInput{Title: "Live", Audience: kb.AudiencePublic, CategoryID: &cat.ID})
	if err != nil {
		t.Fatal(err)
	}
	r.publish(t, ws, a.ID)
	if _, err = r.svc.Update(r.ctx, as(ws, "pub"), article.UpdateInput{ID: a.ID, ExpectedVersion: 1, Audience: ptr(kb.AudienceInternal)}); err != nil {
		t.Fatalf("the audience of a published article needs kb.publish: %v", err)
	}
	if _, err = r.svc.Update(r.ctx, as(ws, "author1"), article.UpdateInput{ID: a.ID, ExpectedVersion: 2, Audience: ptr(kb.AudienceCustomers)}); code(err) != "forbidden" {
		t.Fatalf("an author without kb.publish changing the audience of a published article: %v", err)
	}
}

func TestDraftViewIsPerArticleForAnAuthorOwnOnly(t *testing.T) {
	r, ws := realRig(t, "realdraft", personas())
	a, _ := r.svc.Create(r.ctx, as(ws, "author1"), article.CreateInput{Title: "Secret draft"})
	if v, err := r.svc.Get(r.ctx, as(ws, "author1"), article.GetQuery{ID: a.ID, View: "draft"}); err != nil || v.Draft == nil {
		t.Fatalf("an author sees the draft of the article they created: %v", err)
	}
	if _, err := r.svc.Get(r.ctx, as(ws, "author2"), article.GetQuery{ID: a.ID, View: "draft"}); code(err) != "not_found" {
		t.Fatalf("another own_only author asking for the draft: %v", err)
	}
	if _, err := r.svc.Get(r.ctx, as(ws, "reader"), article.GetQuery{ID: a.ID, View: "draft"}); code(err) != "not_found" {
		t.Fatalf("an internal reader asking for the draft: %v", err)
	}
}

// P1-4: a stale delete or restore of a kb.delete holder who cannot read the article gets a conflict WITHOUT the article.
func TestStaleDeleteDoesNotDiscloseTheArticleToAHolderWhoCannotReadIt(t *testing.T) {
	r, ws := realRig(t, "realconflict", personas())
	a, _ := r.svc.Create(r.ctx, as(ws, "author1"), article.CreateInput{Title: "Hidden title"})
	err := r.svc.Delete(r.ctx, as(ws, "del"), article.DeleteInput{ID: a.ID, ExpectedVersion: 9})
	ae := asAppErr(err)
	if ae == nil || ae.Code != "conflict" {
		t.Fatalf("stale delete: %v", err)
	}
	if _, has := ae.Extensions["current"]; has {
		t.Fatalf("the conflict carries the article to a holder of kb.delete who cannot read it: %#v", ae.Extensions["current"])
	}
}

func TestStaleDeleteGivesTheCurrentArticleToAReader(t *testing.T) {
	ps := personas()
	ps["admin"] = append(append([]authz.Cell{}, cellsAuthor...), append(cellsDeleter, cell(article.AtomPublish))...)
	r, ws := realRig(t, "realconflict2", ps)
	a, _ := r.svc.Create(r.ctx, as(ws, "admin"), article.CreateInput{Title: "Visible to staff"})
	ae := asAppErr(r.svc.Delete(r.ctx, as(ws, "admin"), article.DeleteInput{ID: a.ID, ExpectedVersion: 9}))
	if ae == nil || ae.Extensions["current"] == nil {
		t.Fatalf("an author who deletes gets the current article on a stale version: %+v", ae)
	}
}
