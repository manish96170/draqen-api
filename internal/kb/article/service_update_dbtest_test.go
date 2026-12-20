//go:build dbtest

package article_test

import (
	"encoding/json"
	"errors"
	"testing"

	"github.com/manish96170/draqen-api/internal/kb"
	"github.com/manish96170/draqen-api/internal/kb/article"
	"github.com/manish96170/draqen-api/internal/platform/apperr"
)

func doc(text string) json.RawMessage {
	b, _ := json.Marshal(map[string]any{"type": "doc", "content": []any{map[string]any{"type": "paragraph", "content": []any{map[string]any{"type": "text", "text": text}}}}})
	return b
}

func TestAutosaveUpdatesTheDraftRowInPlace(t *testing.T) {
	ws := uid("autosave")
	r := newRig(t, ws)
	a := r.create(t, ws, article.CreateInput{Title: "Draft"})
	b, err := r.svc.Update(r.ctx, internal(ws), article.UpdateInput{ID: a.ID, ExpectedVersion: 1, Title: ptr("Edited"), Body: doc("first")})
	if err != nil || b.Version != 2 || b.Draft.Title != "Edited" || b.Draft.Body.Text != "first" || b.Draft.VersionID != a.Draft.VersionID {
		t.Fatalf("autosave: %+v %v", b.Draft, err)
	}
	c, err := r.svc.Update(r.ctx, internal(ws), article.UpdateInput{ID: a.ID, ExpectedVersion: 2, Body: doc("second")})
	if err != nil || c.Version != 3 || c.Draft.Body.Text != "second" || c.Draft.Title != "Edited" {
		t.Fatalf("second autosave: %v", err)
	}
	if n := r.ownerInt(t, ws, `SELECT count(*) FROM kb_article_versions WHERE article_id = $1`, a.ID); n != 1 {
		t.Fatalf("version rows %d: autosave must not create a version row", n)
	}
	for _, typ := range []string{"kb_article.updated", "kb_article.version_created"} {
		if n := r.ownerInt(t, ws, `SELECT count(*) FROM outbox WHERE workspace_id = $1 AND type = '`+typ+`'`, ws); n != 0 {
			t.Fatalf("%s emitted %d times by a content autosave", typ, n)
		}
	}
}

func TestExpectedVersionIsRequiredAndAStaleOneReturnsTheCurrentArticle(t *testing.T) {
	ws := uid("ver")
	r := newRig(t, ws)
	a := r.create(t, ws, article.CreateInput{Title: "V"})
	for _, v := range []int{0, -3} {
		if _, err := r.svc.Update(r.ctx, internal(ws), article.UpdateInput{ID: a.ID, ExpectedVersion: v, Title: ptr("x")}); code(err) != "required" {
			t.Fatalf("version %d: %v", v, err)
		}
	}
	if _, err := r.svc.Update(r.ctx, internal(ws), article.UpdateInput{ID: a.ID, ExpectedVersion: 1, Title: ptr("Won")}); err != nil {
		t.Fatal(err)
	}
	_, err := r.svc.Update(r.ctx, internal(ws), article.UpdateInput{ID: a.ID, ExpectedVersion: 1, Title: ptr("Lost")})
	var ae *apperr.Error
	if !errors.As(err, &ae) || ae.Code != apperr.CodeConflict {
		t.Fatalf("stale: %v", err)
	}
	cur, ok := ae.Extensions["current"].(article.Article)
	if !ok || cur.ID != a.ID || cur.Version != 2 || cur.Draft == nil || cur.Draft.Title != "Won" {
		t.Fatalf("the 409 must carry the current article: %#v", ae.Extensions["current"])
	}
	if err = r.svc.Delete(r.ctx, internal(ws), article.DeleteInput{ID: a.ID, ExpectedVersion: 1}); code(err) != "conflict" {
		t.Fatalf("stale delete: %v", err)
	}
	if err = r.svc.Delete(r.ctx, internal(ws), article.DeleteInput{ID: a.ID}); code(err) != "required" {
		t.Fatalf("delete without a version: %v", err)
	}
}

func TestMetadataChangeEmitsAndRenamesTheSlug(t *testing.T) {
	ws := uid("meta")
	r := newRig(t, ws)
	cat := r.cat(t, ws, "Help", kb.AudiencePublic, nil)
	a := r.create(t, ws, article.CreateInput{Title: "Meta"})
	b, err := r.svc.Update(r.ctx, internal(ws), article.UpdateInput{ID: a.ID, ExpectedVersion: 1, Category: article.Some(&cat.ID), Slug: ptr("renamed"),
		Tags: article.Some([]string{"B", "a"}), Audience: ptr(kb.AudienceCustomers)})
	if err != nil || b.Slug != "renamed" || b.Path != "help/renamed" || b.Audience != kb.AudienceCustomers || b.Draft.Audience != kb.AudienceCustomers || b.Version != 2 {
		t.Fatalf("metadata: %+v %v", b, err)
	}
	if n := r.ownerInt(t, ws, `SELECT count(*) FROM outbox WHERE workspace_id = $1 AND type = 'kb_article.updated'`, ws); n != 1 {
		t.Fatalf("updated events %d", n)
	}
	if n := r.ownerInt(t, ws, `SELECT count(*) FROM kb_slug_redirects WHERE workspace_id = $1`, ws); n != 0 {
		t.Fatalf("a draft article writes no redirect: %d", n)
	}
	if _, err = r.svc.Update(r.ctx, internal(ws), article.UpdateInput{ID: a.ID, ExpectedVersion: 2, Slug: ptr("Bad Slug")}); err == nil {
		t.Fatal("invalid slug accepted")
	}
	other := r.create(t, ws, article.CreateInput{Title: "Other", CategoryID: &cat.ID})
	if _, err = r.svc.Update(r.ctx, internal(ws), article.UpdateInput{ID: other.ID, ExpectedVersion: 1, Slug: ptr("renamed")}); code(err) != kb.CodeSlugTaken {
		t.Fatalf("taken slug on update: %v", err)
	}
}

func TestPublishedArticleRulesOnPatch(t *testing.T) {
	ws := uid("pubpatch")
	r := newRig(t, ws)
	cat := r.cat(t, ws, "Docs", kb.AudienceCustomers, nil)
	pub := r.cat(t, ws, "Open", kb.AudiencePublic, nil)
	a := r.create(t, ws, article.CreateInput{Title: "Live", Audience: kb.AudienceCustomers, CategoryID: &cat.ID})
	r.publish(t, ws, a.ID)
	cur, _ := r.svc.Get(r.ctx, internal(ws), article.GetQuery{ID: a.ID, View: "draft"})
	_, err := r.svc.Update(r.ctx, internal(ws), article.UpdateInput{ID: a.ID, ExpectedVersion: cur.Version, Audience: ptr(kb.AudiencePublic)})
	if code(err) != article.CodeAudienceExceeds {
		t.Fatalf("widening a published article past its category: %v", err)
	}
	if _, err = r.svc.Update(r.ctx, internal(ws), article.UpdateInput{ID: a.ID, ExpectedVersion: cur.Version, Category: article.Some(&pub.ID), Audience: ptr(kb.AudiencePublic)}); err != nil {
		t.Fatalf("move to a public category and widen: %v", err)
	}
	// RULE-13: a slug change of a published public article leaves a redirect from the old path.
	cur, _ = r.svc.Get(r.ctx, internal(ws), article.GetQuery{ID: a.ID, View: "draft"})
	if _, err = r.svc.Update(r.ctx, internal(ws), article.UpdateInput{ID: a.ID, ExpectedVersion: cur.Version, Slug: ptr("live-2")}); err != nil {
		t.Fatal(err)
	}
	if n := r.ownerInt(t, ws, `SELECT count(*) FROM kb_slug_redirects WHERE workspace_id = $1 AND target_type = 'article' AND target_id = $2 AND old_path IN ('open/live', 'docs/live')`, ws, a.ID); n < 1 {
		t.Fatalf("redirects %d", n)
	}
	if n := r.ownerInt(t, ws, `SELECT count(*) FROM kb_slug_redirects WHERE workspace_id = $1 AND old_path = 'open/live-2'`, ws); n != 0 {
		t.Fatal("the live path must not have a redirect")
	}
}

func TestSlugBackOntoARedirectedPathDropsTheRedirect(t *testing.T) {
	ws := uid("b83")
	r := newRig(t, ws)
	cat := r.cat(t, ws, "Pub", kb.AudiencePublic, nil)
	a := r.create(t, ws, article.CreateInput{Title: "Name", Audience: kb.AudiencePublic, CategoryID: &cat.ID, Slug: "first"})
	r.publish(t, ws, a.ID)
	v := 1
	for _, slug := range []string{"second", "first"} {
		got, err := r.svc.Update(r.ctx, internal(ws), article.UpdateInput{ID: a.ID, ExpectedVersion: v, Slug: ptr(slug)})
		if err != nil {
			t.Fatal(err)
		}
		v = got.Version
	}
	if n := r.ownerInt(t, ws, `SELECT count(*) FROM kb_slug_redirects WHERE workspace_id = $1 AND old_path = 'pub/first'`, ws); n != 0 {
		t.Fatal("B83: creating or renaming onto a path deletes the redirect from that exact path")
	}
	if n := r.ownerInt(t, ws, `SELECT count(*) FROM kb_slug_redirects WHERE workspace_id = $1 AND old_path = 'pub/second'`, ws); n != 1 {
		t.Fatal("the redirect of the path left behind stays")
	}
}
