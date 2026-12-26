//go:build dbtest

package article_test

import (
	"testing"

	"github.com/manish96170/draqen-api/internal/kb"
	"github.com/manish96170/draqen-api/internal/kb/article"
)

func TestUnpublishKeepsTheContentAsTheWorkingDraft(t *testing.T) {
	ws := uid("unp-keep")
	r := newRig(t, ws)
	c := r.cat(t, ws, "Pub", kb.AudiencePublic, nil)
	p := r.pub(t, ws, r.ready(t, ws, "Keep", kb.AudiencePublic, &c))
	u, err := r.svc.Unpublish(r.ctx, internal(ws), article.TransitionInput{ID: p.ID, ExpectedVersion: p.Version})
	if err != nil || u.Status != kb.StatusDraft || u.Draft == nil || u.Draft.Body.Text != "text of Keep" || u.Draft.State != "draft" || u.PublishedVersionID == nil {
		t.Fatalf("%v %+v", err, u)
	}
	if n := r.count(t, ws, `SELECT count(*) FROM kb_article_versions WHERE article_id = $1 AND state = 'published'`, p.ID); n != 0 {
		t.Fatal("a published version is left")
	}
	if n := r.count(t, ws, `SELECT count(*) FROM kb_slug_redirects WHERE target_id = $1`, p.ID); n != 0 {
		t.Fatal("unpublish writes no redirect (RULE-8: 404)")
	}
	again := r.pub(t, ws, u)
	if again.Status != kb.StatusPublished {
		t.Fatal("an unpublished article publishes again")
	}
}

func TestUnpublishKeepsANewerDraft(t *testing.T) {
	ws := uid("unp-newer")
	r := newRig(t, ws)
	p := r.pub(t, ws, r.ready(t, ws, "Newer", kb.AudienceInternal, nil))
	b, _ := r.svc.Update(r.ctx, internal(ws), article.UpdateInput{ID: p.ID, ExpectedVersion: p.Version, Body: doc("newer draft")})
	u, err := r.svc.Unpublish(r.ctx, internal(ws), article.TransitionInput{ID: p.ID, ExpectedVersion: b.Version})
	if err != nil || u.Draft.Body.Text != "newer draft" {
		t.Fatalf("%v %+v", err, u)
	}
}

func TestArchiveOfAnArticleInReviewResetsTheReview(t *testing.T) {
	ws := uid("arch-review")
	r := newRig(t, ws)
	a := r.ready(t, ws, "A", kb.AudienceInternal, nil)
	s, _ := r.svc.SubmitReview(r.ctx, internal(ws), article.SubmitReviewInput{ID: a.ID, ExpectedVersion: a.Version})
	out, err := r.svc.Archive(r.ctx, internal(ws), article.TransitionInput{ID: a.ID, ExpectedVersion: s.Version})
	if err != nil || out.Status != kb.StatusArchived || out.Draft.State != "draft" || out.Draft.ReviewState != nil {
		t.Fatalf("%v %+v", err, out)
	}
}

func TestMarkReviewedMovesTheReviewDate(t *testing.T) {
	ws := uid("mark")
	r := newRig(t, ws)
	r.at(t0)
	r.svc.WithPublishDeps(article.PublishDeps{Settings: article.StaticSettings{DueDays: 30}})
	d := r.ready(t, ws, "M", kb.AudienceInternal, nil)
	if _, err := r.svc.MarkReviewed(r.ctx, internal(ws), article.TransitionInput{ID: d.ID, ExpectedVersion: d.Version}); code(err) != article.CodeInvalidState {
		t.Fatalf("a draft has no review date: %v", err)
	}
	p := r.pub(t, ws, d)
	m, err := r.svc.MarkReviewed(r.ctx, internal(ws), article.TransitionInput{ID: p.ID, ExpectedVersion: p.Version})
	if err != nil || m.ReviewDueAt == nil || !m.ReviewDueAt.Equal(t0.AddDate(0, 0, 30)) || m.Status != kb.StatusPublished {
		t.Fatalf("%v %v", err, m.ReviewDueAt)
	}
}

func TestAuthorizationOfTheWriters(t *testing.T) {
	ws := uid("authz-writers")
	r := newRig(t, ws)
	a := r.ready(t, ws, "Z", kb.AudienceInternal, nil)
	r.auth.DenyAtoms("kb.publish")
	if _, err := r.svc.Publish(r.ctx, internal(ws), article.PublishInput{ID: a.ID, ExpectedVersion: a.Version}); code(err) != "forbidden" {
		t.Fatalf("publish: %v", err)
	}
	if _, err := r.svc.Archive(r.ctx, internal(ws), article.TransitionInput{ID: a.ID, ExpectedVersion: a.Version}); code(err) != "forbidden" {
		t.Fatalf("archive: %v", err)
	}
	if _, err := r.svc.CancelSchedule(r.ctx, internal(ws), article.CancelScheduleInput{ID: a.ID}); code(err) != "forbidden" {
		t.Fatalf("cancel: %v", err)
	}
	r.auth.DenyAtoms("kb.review")
	if _, err := r.svc.Review(r.ctx, r.second(t, ws), article.ReviewInput{ID: a.ID, ExpectedVersion: a.Version, Decision: article.DecisionApprove}); code(err) != "forbidden" {
		t.Fatalf("review: %v", err)
	}
	r.auth.DenyAtoms("kb.author")
	if _, err := r.svc.SubmitReview(r.ctx, internal(ws), article.SubmitReviewInput{ID: a.ID, ExpectedVersion: a.Version}); code(err) != "forbidden" {
		t.Fatalf("submit: %v", err)
	}
}
