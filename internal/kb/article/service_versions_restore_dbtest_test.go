//go:build dbtest

package article_test

import (
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/kb"
	"github.com/manish96170/draqen-api/internal/kb/article"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

func (r *rig) restoreV(actor reqctx.Actor, id uuid.UUID, no, version int) (article.Article, error) {
	return r.svc.RestoreVersion(r.ctx, actor, article.RestoreVersionInput{ID: id, VersionNo: no, ExpectedVersion: version})
}

// versionsOf counts the version rows of an article.
func (r *rig) versionsOf(t *testing.T, ws uuid.UUID, id uuid.UUID) int {
	t.Helper()
	return r.count(t, ws, `SELECT count(*) FROM kb_article_versions WHERE article_id = $1`, id)
}

const restored = "kb_article.version_restored"

func TestRestoreVersionMakesANewDraftAndFreezesTheOldOne(t *testing.T) {
	ws := uid("rv-basic")
	r := newRig(t, ws)
	a := r.ready(t, ws, "A", kb.AudienceInternal, nil)
	r.addVersions(t, ws, a, 2, 3)
	prev := r.events(t, ws)
	out, err := r.restoreV(internal(ws), a.ID, 2, a.Version)
	if err != nil || out.Draft == nil || out.Draft.VersionNo != 4 || out.Title != "v2" || out.Version != a.Version+1 || out.PublishedVersionID != nil {
		t.Fatalf("%v %+v", err, out)
	}
	if n := r.versionsOf(t, ws, a.ID); n != 4 {
		t.Fatalf("%d version rows, want 4", n)
	}
	if n := r.count(t, ws, `SELECT count(*) FROM kb_article_versions v JOIN kb_articles a ON a.draft_version_id = v.id
WHERE a.id = $1 AND v.version_no = 4 AND v.state = 'draft' AND v.title = 'v2' AND v.body_text = 'v2' AND v.review_state IS NULL`, a.ID); n != 1 {
		t.Fatal("the new working draft is not the copy of version 2")
	}
	if n := r.count(t, ws, `SELECT count(*) FROM kb_article_versions WHERE article_id = $1 AND version_no = 1 AND state = 'draft' AND body_text = 'text of A'`, a.ID); n != 1 {
		t.Fatal("the old working draft is not kept as it was")
	}
	if got := delta(prev, r.events(t, ws)); len(got) != 1 || got[0] != restored {
		t.Fatalf("events %v, want only %s", got, restored)
	}
}

func TestRestoreOfTheWorkingDraftIsANoOp(t *testing.T) {
	ws := uid("rv-head")
	r := newRig(t, ws)
	a := r.ready(t, ws, "A", kb.AudienceInternal, nil)
	prev := r.events(t, ws)
	out, err := r.restoreV(internal(ws), a.ID, 1, a.Version)
	if err != nil || out.Version != a.Version || r.versionsOf(t, ws, a.ID) != 1 || len(delta(prev, r.events(t, ws))) != 0 {
		t.Fatalf("%v %+v", err, out)
	}
	r.addVersions(t, ws, a, 2, 2)
	b, err := r.restoreV(internal(ws), a.ID, 2, a.Version)
	if err != nil {
		t.Fatal(err)
	}
	again, err := r.restoreV(internal(ws), a.ID, 3, b.Version)
	if err != nil || again.Version != b.Version || r.versionsOf(t, ws, a.ID) != 3 {
		t.Fatalf("restoring the new working draft (version 3), as a client retry would, must not write: %v %+v", err, again)
	}
}

func TestRestoreNeverTouchesThePublishedVersion(t *testing.T) {
	ws := uid("rv-pub")
	r := newRig(t, ws)
	p := r.pub(t, ws, r.ready(t, ws, "P", kb.AudienceInternal, nil))
	prev := r.events(t, ws)
	out, err := r.restoreV(internal(ws), p.ID, 1, p.Version)
	if err != nil || out.Status != kb.StatusPublished || out.Draft == nil || out.Draft.VersionNo != 2 || *out.PublishedVersionID != *p.PublishedVersionID || out.Body.Text != "text of P" {
		t.Fatalf("%v %+v", err, out)
	}
	if n := r.count(t, ws, `SELECT count(*) FROM kb_article_versions WHERE article_id = $1 AND version_no = 1 AND state = 'published'`, p.ID); n != 1 {
		t.Fatal("the published version changed")
	}
	if got := delta(prev, r.events(t, ws)); len(got) != 1 || got[0] != restored {
		t.Fatalf("events %v, want only %s", got, restored)
	}
	pubd, err := r.svc.Publish(r.ctx, internal(ws), article.PublishInput{ID: p.ID, ExpectedVersion: out.Version})
	if err != nil || pubd.PublishedVersionID == nil || *pubd.PublishedVersionID != out.Draft.VersionID {
		t.Fatalf("the restored draft publishes like any draft: %v %+v", err, pubd)
	}
}

func TestRestoreFromReviewGoesBackToDraftAndKeepsTheSchedule(t *testing.T) {
	ws := uid("rv-review")
	r := newRig(t, ws)
	r.at(t0)
	a := r.ready(t, ws, "R", kb.AudienceInternal, nil)
	at := t0.Add(time.Hour)
	scheduled, err := r.svc.Publish(r.ctx, internal(ws), article.PublishInput{ID: a.ID, ExpectedVersion: a.Version, PublishAt: &at})
	if err != nil || scheduled.ScheduledPublishAt == nil {
		t.Fatalf("schedule: %v %+v", err, scheduled)
	}
	sch, err := r.svc.SubmitReview(r.ctx, internal(ws), article.SubmitReviewInput{ID: a.ID, ExpectedVersion: scheduled.Version})
	if err != nil || sch.Status != kb.StatusInReview {
		t.Fatalf("submit: %v %+v", err, sch)
	}
	r.addVersions(t, ws, a, 2, 2)
	prev := r.events(t, ws)
	out, err := r.restoreV(internal(ws), a.ID, 2, sch.Version)
	if err != nil || out.Status != kb.StatusDraft || out.ScheduledPublishAt == nil || !out.ScheduledPublishAt.Equal(at) {
		t.Fatalf("%v %+v", err, out)
	}
	if n := r.count(t, ws, `SELECT count(*) FROM kb_article_versions WHERE article_id = $1 AND version_no = 1 AND state = 'draft' AND review_state IS NULL`, a.ID); n != 1 {
		t.Fatal("the frozen draft keeps a review that was withdrawn")
	}
	got := delta(prev, r.events(t, ws))
	if len(got) != 2 || got[0] != "kb_article.status_changed:draft" || got[1] != restored {
		t.Fatalf("events %v", got)
	}
}
