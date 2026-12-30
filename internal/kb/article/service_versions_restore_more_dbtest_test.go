//go:build dbtest

package article_test

import (
	"testing"
	"time"

	"github.com/manish96170/draqen-api/internal/kb"
	"github.com/manish96170/draqen-api/internal/kb/article"
)

func TestRestoreOnAPublishedArticleWithADraftInReviewWithdrawsTheReview(t *testing.T) {
	ws := uid("rv-pub-review")
	r := newRig(t, ws)
	p := r.pub(t, ws, r.ready(t, ws, "P", kb.AudienceInternal, nil))
	up, err := r.svc.Update(r.ctx, internal(ws), article.UpdateInput{ID: p.ID, ExpectedVersion: p.Version, Body: doc("newer draft")})
	if err != nil {
		t.Fatal(err)
	}
	sub, err := r.svc.SubmitReview(r.ctx, internal(ws), article.SubmitReviewInput{ID: p.ID, ExpectedVersion: up.Version})
	if err != nil || sub.Status != kb.StatusPublished || sub.Draft.State != "in_review" {
		t.Fatalf("submit: %v %+v", err, sub)
	}
	prev := r.events(t, ws)
	out, err := r.restoreV(internal(ws), p.ID, 1, sub.Version)
	if err != nil || out.Status != kb.StatusPublished || out.Draft == nil || out.Draft.State != "draft" || out.Draft.VersionNo != 3 {
		t.Fatalf("%v %+v", err, out)
	}
	if n := r.count(t, ws, `SELECT count(*) FROM kb_article_versions WHERE article_id = $1 AND version_no = 2 AND state = 'draft' AND review_state IS NULL`, p.ID); n != 1 {
		t.Fatal("the frozen draft keeps its review")
	}
	if got := delta(prev, r.events(t, ws)); len(got) != 1 || got[0] != restored {
		t.Fatalf("events %v, want only %s (the status does not move)", got, restored)
	}
}

func TestScheduledRestoreFailsTheReviewGateWhenTheJobFires(t *testing.T) {
	ws := uid("rv-gate")
	r := newRig(t, ws)
	f := r.at(t0)
	r.svc.WithPublishDeps(article.PublishDeps{Settings: article.StaticSettings{Require: true}})
	rev := r.second(t, ws)
	a := r.ready(t, ws, "G", kb.AudienceInternal, nil)
	s, err := r.svc.SubmitReview(r.ctx, internal(ws), article.SubmitReviewInput{ID: a.ID, ExpectedVersion: a.Version})
	if err != nil {
		t.Fatal(err)
	}
	ap, err := r.svc.Review(r.ctx, rev, article.ReviewInput{ID: a.ID, ExpectedVersion: s.Version, Decision: article.DecisionApprove})
	if err != nil {
		t.Fatal(err)
	}
	at := t0.Add(time.Hour)
	sch, err := r.svc.Publish(r.ctx, internal(ws), article.PublishInput{ID: a.ID, ExpectedVersion: ap.Version, PublishAt: &at})
	if err != nil || sch.ScheduledPublishAt == nil {
		t.Fatalf("schedule: %v %+v", err, sch)
	}
	r.addVersions(t, ws, a, 2, 2)
	out, err := r.restoreV(internal(ws), a.ID, 2, sch.Version)
	if err != nil || out.ScheduledPublishAt == nil {
		t.Fatalf("restore: %v %+v", err, out)
	}
	f.Set(t0.Add(2 * time.Hour))
	if err = runJob(r.dueJobs(t, ws, r.svc), r, ws); err != nil {
		t.Fatal(err)
	}
	if got := r.failed(t, ws, a.ID); len(got) != 1 || got[0] != "review_required" {
		t.Fatalf("reasons %v, want [review_required]", got)
	}
	if r.status(t, ws, a.ID) == "published" {
		t.Fatal("the unreviewed restored draft must not publish")
	}
}

func TestRestoreOfAStoredBodyThatNoLongerValidatesIs422(t *testing.T) {
	ws := uid("rv-badbody")
	r := newRig(t, ws)
	a := r.ready(t, ws, "A", kb.AudienceInternal, nil)
	r.addVersions(t, ws, a, 2, 2)
	r.owner(t, ws, `UPDATE kb_article_versions SET body_json = '{"schema":1,"doc":{"type":"doc","content":[{"type":"gone_node"}]}}'::jsonb
WHERE article_id = '`+a.ID.String()+`'::uuid AND version_no = 2`)
	_, err := r.restoreV(internal(ws), a.ID, 2, a.Version)
	if code(err) != article.CodeVersionBody {
		t.Fatalf("got %v, want %s", err, article.CodeVersionBody)
	}
	if n := r.versionsOf(t, ws, a.ID); n != 2 {
		t.Fatalf("%d version rows, the failed restore must write nothing", n)
	}
}

func TestRestoreOfADeletedArticleAndOfAnotherArticlesVersionIs404(t *testing.T) {
	ws := uid("rv-404")
	r := newRig(t, ws)
	a := r.ready(t, ws, "A", kb.AudienceInternal, nil)
	b := r.ready(t, ws, "B", kb.AudienceInternal, nil)
	r.addVersions(t, ws, b, 2, 2)
	if _, err := r.restoreV(internal(ws), a.ID, 2, a.Version); code(err) != "not_found" {
		t.Fatalf("version 2 exists on B only: %v", err)
	}
	if n := r.versionsOf(t, ws, a.ID); n != 1 {
		t.Fatalf("%d rows on A", n)
	}
	if err := r.svc.Delete(r.ctx, internal(ws), article.DeleteInput{ID: b.ID, ExpectedVersion: b.Version}); err != nil {
		t.Fatal(err)
	}
	if _, err := r.restoreV(internal(ws), b.ID, 1, b.Version+1); code(err) != "not_found" {
		t.Fatalf("a deleted article: %v", err)
	}
	if n := r.versionsOf(t, ws, b.ID); n != 2 {
		t.Fatalf("%d rows on the deleted B", n)
	}
}
