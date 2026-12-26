//go:build dbtest

package article_test

import (
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/kb"
	"github.com/manish96170/draqen-api/internal/kb/article"
)

// The answer of a writer is projected to the actor: an actor who cannot read drafts gets no draft, review fields, schedule or ids of people.
func TestWriterAnswersAreProjectedToTheActor(t *testing.T) {
	ws := uid("fu-project")
	r := newRig(t, ws)
	c := r.cat(t, ws, "Pub", kb.AudiencePublic, nil)
	a := r.ready(t, ws, "P", kb.AudiencePublic, &c)
	out, err := r.svc.Publish(r.ctx, customer(ws, 1), article.PublishInput{ID: a.ID, ExpectedVersion: a.Version})
	if err != nil {
		t.Fatal(err)
	}
	if out.Draft != nil || out.DraftVersionID != nil || out.ScheduledPublishAt != nil || out.OwnerID != nil || out.ReviewDueAt != nil {
		t.Fatalf("a reader-class actor got authoring fields: %+v", out)
	}
	cur, _ := r.svc.Get(r.ctx, internal(ws), article.GetQuery{ID: a.ID, View: "draft"})
	staff, err := r.svc.MarkReviewed(r.ctx, internal(ws), article.TransitionInput{ID: a.ID, ExpectedVersion: cur.Version})
	if err != nil || staff.ReviewDueAt == nil {
		t.Fatalf("an author keeps the authoring view: %v", err)
	}
	b := r.ready(t, ws, "Q", kb.AudienceInternal, nil)
	hidden, err := r.svc.SubmitReview(r.ctx, customer(ws, 1), article.SubmitReviewInput{ID: b.ID, ExpectedVersion: b.Version})
	if err != nil || hidden.Draft != nil || hidden.Title != "" || hidden.ID != b.ID {
		t.Fatalf("an article the actor cannot read comes back as a bare id: %v %+v", err, hidden)
	}
}

// After the kb plan lapsed the de-escalating writers still work (content can be taken down); the escalating ones answer 402.
func TestLapsedPlanStillAllowsTakingContentDown(t *testing.T) {
	ws := uid("fu-lapse")
	r := newRig(t, ws)
	p := r.pub(t, ws, r.ready(t, ws, "L", kb.AudienceInternal, nil))
	b := r.ready(t, ws, "M", kb.AudienceInternal, nil)
	r.svc.WithPublishDeps(article.PublishDeps{Entitlements: article.AllowAll{Deny: []string{"kb"}}})
	if _, err := r.svc.Publish(r.ctx, internal(ws), article.PublishInput{ID: b.ID, ExpectedVersion: b.Version}); code(err) != "entitlement_required" {
		t.Fatalf("publish: %v", err)
	}
	if _, err := r.svc.SubmitReview(r.ctx, internal(ws), article.SubmitReviewInput{ID: b.ID, ExpectedVersion: b.Version}); code(err) != "entitlement_required" {
		t.Fatalf("submit: %v", err)
	}
	at := t0.Add(time.Hour)
	_ = at
	u, err := r.svc.Unpublish(r.ctx, internal(ws), article.TransitionInput{ID: p.ID, ExpectedVersion: p.Version})
	if err != nil || u.Status != kb.StatusDraft {
		t.Fatalf("unpublish after a lapse: %v", err)
	}
	if _, err = r.svc.Archive(r.ctx, internal(ws), article.TransitionInput{ID: b.ID, ExpectedVersion: b.Version}); err != nil {
		t.Fatalf("archive after a lapse: %v", err)
	}
	if _, err = r.svc.CancelSchedule(r.ctx, internal(ws), article.CancelScheduleInput{ID: p.ID}); err != nil {
		t.Fatalf("cancel after a lapse: %v", err)
	}
}

func TestSubmitReviewChecksTheReviewer(t *testing.T) {
	ws := uid("fu-reviewer")
	r := newRig(t, ws)
	nobody := uuid.New()
	r.svc.WithPublishDeps(article.PublishDeps{Reviewers: article.StaticReviewers{Not: []uuid.UUID{nobody}}})
	a := r.ready(t, ws, "R", kb.AudienceInternal, nil)
	_, err := r.svc.SubmitReview(r.ctx, internal(ws), article.SubmitReviewInput{ID: a.ID, ExpectedVersion: a.Version, ReviewerID: &nobody})
	if code(err) != "not_reviewer" {
		t.Fatalf("got %v", err)
	}
	if n := r.count(t, ws, `SELECT count(*) FROM kb_articles WHERE id = $1 AND status = 'draft'`, a.ID); n != 1 {
		t.Fatal("a refused submit wrote the article")
	}
}

func TestNewRefusesMissingPublishDeps(t *testing.T) {
	r := newRig(t, uid("fu-deps"))
	if _, err := article.New(r.h, r.auth, article.PgStore{}, uuid.New, r.ring, article.PublishDeps{}); err == nil {
		t.Fatal("New accepted empty publish deps")
	}
}

func TestDeleteAndPublicNarrowingBumpTheSite(t *testing.T) {
	ws := uid("fu-site")
	r := newRig(t, ws)
	r.owner(t, ws, `INSERT INTO kb_sites (id, workspace_id, public_slug, is_public_enabled) VALUES (gen_random_uuid(), ':WS:', 'site-fu', true)`)
	c := r.cat(t, ws, "Pub", kb.AudiencePublic, nil)
	v := func() int { return r.count(t, ws, `SELECT content_version FROM kb_sites`) }
	p := r.pub(t, ws, r.ready(t, ws, "S1", kb.AudiencePublic, &c))
	after := v()
	q := r.pub(t, ws, r.ready(t, ws, "S2", kb.AudiencePublic, &c))
	if _, err := r.svc.Update(r.ctx, internal(ws), article.UpdateInput{ID: q.ID, ExpectedVersion: q.Version, Audience: ptr(kb.AudienceInternal)}); err != nil {
		t.Fatal(err)
	}
	mid := v()
	if err := r.svc.Delete(r.ctx, internal(ws), article.DeleteInput{ID: p.ID, ExpectedVersion: p.Version}); err != nil {
		t.Fatal(err)
	}
	if !(after < mid && mid < v()) {
		t.Fatalf("site versions %d %d %d: a public article that left the site must bump it", after, mid, v())
	}
}

// A publish waits for a category writer that holds the chain (FOR UPDATE) and for the language path lock: neither lock may be dropped.
func TestPublishWaitsForTheChainAndLanguageLocks(t *testing.T) {
	l := newLockRig(t, "fu-locks")
	r, ws := l.r, l.ws
	c := r.cat(t, ws, "Cust", kb.AudienceCustomers, nil)
	a := r.ready(t, ws, "K", kb.AudienceCustomers, &c)
	run := func() chan error {
		done := make(chan error, 1)
		go func() {
			_, err := r.svc.Publish(r.ctx, internal(ws), article.PublishInput{ID: a.ID, ExpectedVersion: a.Version})
			done <- err
		}()
		return done
	}
	l.exec(t, `BEGIN`)
	l.exec(t, `SELECT id FROM kb_categories WHERE workspace_id = $1 AND id = $2 FOR UPDATE`, ws, c.ID)
	done := run()
	l.waitForWaiters(t, 1)
	notYet(t, done, "the publish (chain lock)")
	l.exec(t, `COMMIT`)
	if err := finished(t, done, "the publish"); err != nil {
		t.Fatal(err)
	}
	b := r.ready(t, ws, "K2", kb.AudienceCustomers, &c)
	a = b
	l.exec(t, `BEGIN`)
	l.exec(t, `SELECT pg_advisory_xact_lock(hashtextextended($1, 0))`, "kbcat:"+ws.String()+":en")
	done = run()
	l.waitAdvisory(t)
	notYet(t, done, "the publish (language lock)")
	l.exec(t, `COMMIT`)
	if err := finished(t, done, "the publish"); err != nil {
		t.Fatal(err)
	}
}

func TestSlugAndCategoryChangeOfAPublicArticleBumpTheSite(t *testing.T) {
	ws := uid("fu-site2")
	r := newRig(t, ws)
	r.owner(t, ws, `INSERT INTO kb_sites (id, workspace_id, public_slug, is_public_enabled) VALUES (gen_random_uuid(), ':WS:', 'site-fu2', true)`)
	c := r.cat(t, ws, "Pub", kb.AudiencePublic, nil)
	c2 := r.cat(t, ws, "Pub2", kb.AudiencePublic, nil)
	p := r.pub(t, ws, r.ready(t, ws, "S1", kb.AudiencePublic, &c))
	v := func() int { return r.count(t, ws, `SELECT content_version FROM kb_sites`) }
	before := v()
	u, err := r.svc.Update(r.ctx, internal(ws), article.UpdateInput{ID: p.ID, ExpectedVersion: p.Version, Slug: ptr("renamed")})
	if err != nil || v() != before+1 {
		t.Fatalf("slug change: %v %d -> %d", err, before, v())
	}
	if _, err = r.svc.Update(r.ctx, internal(ws), article.UpdateInput{ID: p.ID, ExpectedVersion: u.Version, Category: article.Some(&c2.ID)}); err != nil || v() != before+2 {
		t.Fatalf("category change: %v %d", err, v())
	}
}
