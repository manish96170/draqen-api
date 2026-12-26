//go:build dbtest

package article_test

import (
	"testing"

	"github.com/manish96170/draqen-api/internal/kb"
	"github.com/manish96170/draqen-api/internal/kb/article"
)

func TestReviewFlowAndTheFourEyes(t *testing.T) {
	ws := uid("rev-flow")
	r := newRig(t, ws)
	rev := r.second(t, ws)
	a := r.ready(t, ws, "R", kb.AudienceInternal, nil)
	s, err := r.svc.SubmitReview(r.ctx, internal(ws), article.SubmitReviewInput{ID: a.ID, ExpectedVersion: a.Version, ReviewerID: &rev.UserID})
	if err != nil || s.Status != kb.StatusInReview || s.Draft.State != "in_review" || *s.Draft.ReviewState != "requested" {
		t.Fatalf("submit: %v %+v", err, s)
	}
	if _, err = r.svc.SubmitReview(r.ctx, internal(ws), article.SubmitReviewInput{ID: a.ID, ExpectedVersion: s.Version}); code(err) != article.CodeInvalidState {
		t.Fatalf("second submit: %v", err)
	}
	if _, err = r.svc.Review(r.ctx, internal(ws), article.ReviewInput{ID: a.ID, ExpectedVersion: s.Version, Decision: article.DecisionApprove}); code(err) != "forbidden" {
		t.Fatalf("the author approving their own draft: %v", err)
	}
	if _, err = r.svc.Review(r.ctx, rev, article.ReviewInput{ID: a.ID, ExpectedVersion: s.Version, Decision: article.DecisionRequestChanges}); code(err) != "required" {
		t.Fatalf("request changes without a comment: %v", err)
	}
	ap, err := r.svc.Review(r.ctx, rev, article.ReviewInput{ID: a.ID, ExpectedVersion: s.Version, Decision: article.DecisionApprove})
	if err != nil || ap.Status != kb.StatusDraft || *ap.Draft.ReviewState != "approved" || ap.Draft.State != "draft" || *ap.Draft.ReviewerID != rev.UserID {
		t.Fatalf("approve: %v %+v", err, ap)
	}
	if n := r.count(t, ws, `SELECT count(*) FROM kb_article_versions WHERE id = $1 AND review_hash IS NOT NULL`, ap.Draft.VersionID); n != 1 {
		t.Fatal("approval stored no content hash")
	}
	if _, err = r.svc.Review(r.ctx, rev, article.ReviewInput{ID: a.ID, ExpectedVersion: ap.Version, Decision: article.DecisionApprove}); code(err) != article.CodeInvalidState {
		t.Fatalf("a second decision: %v", err)
	}
}

func TestRequestChangesReturnsTheDraft(t *testing.T) {
	ws := uid("rev-changes")
	r := newRig(t, ws)
	rev := r.second(t, ws)
	a := r.ready(t, ws, "R", kb.AudienceInternal, nil)
	s, _ := r.svc.SubmitReview(r.ctx, internal(ws), article.SubmitReviewInput{ID: a.ID, ExpectedVersion: a.Version})
	out, err := r.svc.Review(r.ctx, rev, article.ReviewInput{ID: a.ID, ExpectedVersion: s.Version, Decision: article.DecisionRequestChanges, Comment: "fix the title"})
	if err != nil || out.Status != kb.StatusDraft || *out.Draft.ReviewState != "changes_requested" || *out.Draft.ReviewComment != "fix the title" {
		t.Fatalf("%v %+v", err, out)
	}
}

func TestAnEditWithdrawsTheReviewAndTheArticleStatus(t *testing.T) {
	ws := uid("rev-edit")
	r := newRig(t, ws)
	a := r.ready(t, ws, "R", kb.AudienceInternal, nil)
	s, _ := r.svc.SubmitReview(r.ctx, internal(ws), article.SubmitReviewInput{ID: a.ID, ExpectedVersion: a.Version})
	e, err := r.svc.Update(r.ctx, internal(ws), article.UpdateInput{ID: a.ID, ExpectedVersion: s.Version, Body: doc("changed")})
	if err != nil || e.Status != kb.StatusDraft || e.Draft.State != "draft" || e.Draft.ReviewState != nil {
		t.Fatalf("an edit of an article in review: %v %+v", err, e)
	}
	if _, err = r.svc.Review(r.ctx, r.second(t, ws), article.ReviewInput{ID: a.ID, ExpectedVersion: e.Version, Decision: article.DecisionApprove}); code(err) != article.CodeInvalidState {
		t.Fatalf("a review of a withdrawn request: %v", err)
	}
}

func TestRequireReviewBindsTheApprovalToTheContent(t *testing.T) {
	ws := uid("rev-hash")
	r := newRig(t, ws)
	r.svc.WithPublishDeps(article.PublishDeps{Settings: article.StaticSettings{Require: true}})
	rev := r.second(t, ws)
	a := r.ready(t, ws, "R", kb.AudienceInternal, nil)
	if _, err := r.svc.Publish(r.ctx, internal(ws), article.PublishInput{ID: a.ID, ExpectedVersion: a.Version}); code(err) != "gate_failed" {
		t.Fatalf("unreviewed: %v", err)
	}
	s, _ := r.svc.SubmitReview(r.ctx, internal(ws), article.SubmitReviewInput{ID: a.ID, ExpectedVersion: a.Version})
	ap, _ := r.svc.Review(r.ctx, rev, article.ReviewInput{ID: a.ID, ExpectedVersion: s.Version, Decision: article.DecisionApprove})
	r.owner(t, ws, `UPDATE kb_article_versions SET body_text = body_text, title = title || ' x' WHERE id = '`+ap.Draft.VersionID.String()+`'`)
	if _, err := r.svc.Publish(r.ctx, internal(ws), article.PublishInput{ID: a.ID, ExpectedVersion: ap.Version}); code(err) != "gate_failed" {
		t.Fatalf("an approval of other content (the hash differs) must not pass: %v", err)
	}
	r.owner(t, ws, `UPDATE kb_article_versions SET title = regexp_replace(title, ' x$', '') WHERE id = '`+ap.Draft.VersionID.String()+`'`)
	if _, err := r.svc.Publish(r.ctx, internal(ws), article.PublishInput{ID: a.ID, ExpectedVersion: ap.Version}); err != nil {
		t.Fatalf("approved content publishes: %v", err)
	}
}

func TestAPublishedArticleCanBeSentToReviewWithItsNewDraft(t *testing.T) {
	ws := uid("rev-pub")
	r := newRig(t, ws)
	a := r.pub(t, ws, r.ready(t, ws, "R", kb.AudienceInternal, nil))
	b, _ := r.svc.Update(r.ctx, internal(ws), article.UpdateInput{ID: a.ID, ExpectedVersion: a.Version, Body: doc("v2")})
	s, err := r.svc.SubmitReview(r.ctx, internal(ws), article.SubmitReviewInput{ID: a.ID, ExpectedVersion: b.Version})
	if err != nil || s.Status != kb.StatusPublished || s.Draft.State != "in_review" {
		t.Fatalf("%v %+v", err, s)
	}
	if _, err = r.svc.SubmitReview(r.ctx, internal(ws), article.SubmitReviewInput{ID: a.ID, ExpectedVersion: a.Version}); code(err) != "conflict" {
		t.Fatalf("stale: %v", err)
	}
}
