//go:build dbtest

package article_test

import (
	"testing"

	"github.com/manish96170/draqen-api/internal/kb"
	"github.com/manish96170/draqen-api/internal/kb/article"
)

func TestPublishSwapsTheVersionsAndLeavesOnePublished(t *testing.T) {
	ws := uid("pub-swap")
	r := newRig(t, ws)
	c := r.cat(t, ws, "Pub", kb.AudiencePublic, nil)
	a := r.pub(t, ws, r.ready(t, ws, "One", kb.AudiencePublic, &c))
	if a.Status != kb.StatusPublished || a.DraftVersionID != nil || a.PublishedVersionID == nil || a.ScheduledPublishAt != nil || a.ReviewDueAt == nil || a.PublishedAt == nil {
		t.Fatalf("head after publish: %+v", a)
	}
	first := *a.PublishedVersionID
	b, err := r.svc.Update(r.ctx, internal(ws), article.UpdateInput{ID: a.ID, ExpectedVersion: a.Version, Body: doc("second text")})
	if err != nil || b.Body.Text == "second text" {
		t.Fatalf("a published article keeps its published body while the draft changes: %v %q", err, b.Body.Text)
	}
	c2 := r.pub(t, ws, b)
	if c2.PublishedVersionID == nil || *c2.PublishedVersionID == first || c2.Body.Text != "second text" || c2.DraftVersionID != nil {
		t.Fatalf("second publish: %+v", c2)
	}
	if n := r.count(t, ws, `SELECT count(*) FROM kb_article_versions WHERE article_id = $1 AND state = 'published'`, a.ID); n != 1 {
		t.Fatalf("%d published versions", n)
	}
	if n := r.count(t, ws, `SELECT count(*) FROM kb_article_versions WHERE article_id = $1 AND state = 'superseded' AND id = $2`, a.ID, first); n != 1 {
		t.Fatal("the first published version is not superseded")
	}
}

func TestPublishWithoutADraftIsNothingToPublish(t *testing.T) {
	ws := uid("pub-nothing")
	r := newRig(t, ws)
	a := r.pub(t, ws, r.ready(t, ws, "One", kb.AudienceInternal, nil))
	_, err := r.svc.Publish(r.ctx, internal(ws), article.PublishInput{ID: a.ID, ExpectedVersion: a.Version})
	if code(err) != article.CodeNothingToPublish {
		t.Fatalf("got %v", err)
	}
}

func TestPublishStateMachine(t *testing.T) {
	ws := uid("pub-states")
	r := newRig(t, ws)
	a := r.ready(t, ws, "S", kb.AudienceInternal, nil)
	arch, err := r.svc.Archive(r.ctx, internal(ws), article.TransitionInput{ID: a.ID, ExpectedVersion: a.Version})
	if err != nil || arch.Status != kb.StatusArchived || arch.ArchivedAt == nil {
		t.Fatalf("archive: %v %+v", err, arch)
	}
	if _, err = r.svc.Publish(r.ctx, internal(ws), article.PublishInput{ID: a.ID, ExpectedVersion: arch.Version}); code(err) != article.CodeNothingToPublish {
		t.Fatalf("publish of archived: %v", err)
	}
	if _, err = r.svc.Archive(r.ctx, internal(ws), article.TransitionInput{ID: a.ID, ExpectedVersion: arch.Version}); code(err) != article.CodeInvalidState {
		t.Fatalf("archive of archived: %v", err)
	}
	if _, err = r.svc.MarkReviewed(r.ctx, internal(ws), article.TransitionInput{ID: a.ID, ExpectedVersion: arch.Version}); code(err) != article.CodeInvalidState {
		t.Fatalf("mark reviewed of archived: %v", err)
	}
	back, err := r.svc.Unpublish(r.ctx, internal(ws), article.TransitionInput{ID: a.ID, ExpectedVersion: arch.Version})
	if err != nil || back.Status != kb.StatusDraft || back.ArchivedAt != nil {
		t.Fatalf("unpublish of archived restores a draft: %v %+v", err, back)
	}
	if _, err = r.svc.Unpublish(r.ctx, internal(ws), article.TransitionInput{ID: a.ID, ExpectedVersion: back.Version}); code(err) != article.CodeInvalidState {
		t.Fatalf("unpublish of a draft: %v", err)
	}
	if _, err = r.svc.Publish(r.ctx, internal(ws), article.PublishInput{ID: a.ID, ExpectedVersion: 1}); code(err) != "conflict" {
		t.Fatalf("stale version: %v", err)
	}
	if _, err = r.svc.Publish(r.ctx, internal(ws), article.PublishInput{ID: a.ID}); code(err) != "required" {
		t.Fatalf("missing version: %v", err)
	}
}

func TestPublishGateFailuresAreAllReportedAndNothingIsWritten(t *testing.T) {
	ws := uid("pub-gates")
	r := newRig(t, ws)
	c := r.cat(t, ws, "Pub", kb.AudiencePublic, nil)
	a := r.create(t, ws, article.CreateInput{Title: "Empty", Audience: kb.AudiencePublic, CategoryID: &c.ID})
	r.owner(t, ws, `UPDATE kb_categories SET audience = 'internal' WHERE id = '`+c.ID.String()+`'`)
	_, err := r.svc.Publish(r.ctx, internal(ws), article.PublishInput{ID: a.ID, ExpectedVersion: a.Version})
	if code(err) != "gate_failed" {
		t.Fatalf("got %v", err)
	}
	if n := r.count(t, ws, `SELECT count(*) FROM kb_articles WHERE id = $1 AND status = 'draft' AND version = $2`, a.ID, a.Version); n != 1 {
		t.Fatal("a failed publish wrote the article")
	}
	if n := r.count(t, ws, `SELECT count(*) FROM outbox WHERE type LIKE 'kb_article.%' AND type <> 'kb_article.created'`); n != 0 {
		t.Fatalf("%d events staged by a failed publish", n)
	}
}

func TestPublishPublicNeedsTheEntitlement(t *testing.T) {
	ws := uid("pub-ent")
	r := newRig(t, ws)
	r.svc.WithPublishDeps(article.PublishDeps{Entitlements: article.AllowAll{Deny: []string{"kb_public"}}})
	c := r.cat(t, ws, "Pub", kb.AudiencePublic, nil)
	a := r.ready(t, ws, "P", kb.AudiencePublic, &c)
	_, err := r.svc.Publish(r.ctx, internal(ws), article.PublishInput{ID: a.ID, ExpectedVersion: a.Version})
	if code(err) != "entitlement_required" {
		t.Fatalf("got %v", err)
	}
	b := r.ready(t, ws, "C", kb.AudienceCustomers, &c)
	if _, err = r.svc.Publish(r.ctx, internal(ws), article.PublishInput{ID: b.ID, ExpectedVersion: b.Version}); err != nil {
		t.Fatalf("a customers article needs only kb: %v", err)
	}
}
