//go:build dbtest

package article_test

import (
	"strings"
	"testing"
	"time"

	"github.com/manish96170/draqen-api/internal/kb"
	"github.com/manish96170/draqen-api/internal/kb/article"
)

// The event staging inventory: what each writer stages in its own transaction (types, in order) and the audit rows written with them.
func TestEventInventoryOfTheWriters(t *testing.T) {
	ws := uid("inv")
	r := newRig(t, ws)
	r.at(t0)
	rev := r.second(t, ws)
	a := r.ready(t, ws, "I", kb.AudienceInternal, nil)
	cur := func() article.Article {
		o, err := r.svc.Get(r.ctx, internal(ws), article.GetQuery{ID: a.ID, View: "draft"})
		must(t, err)
		return o
	}
	tr := func() article.TransitionInput {
		return article.TransitionInput{ID: a.ID, ExpectedVersion: cur().Version}
	}
	at := t0.Add(time.Hour)
	steps := []struct {
		name string
		do   func() error
		want string
	}{
		{"submit", func() error {
			_, err := r.svc.SubmitReview(r.ctx, internal(ws), article.SubmitReviewInput{ID: a.ID, ExpectedVersion: a.Version})
			return err
		}, "kb_article.status_changed:in_review"},
		{"approve", func() error {
			_, err := r.svc.Review(r.ctx, rev, article.ReviewInput{ID: a.ID, ExpectedVersion: cur().Version, Decision: article.DecisionApprove})
			return err
		}, "kb_article.status_changed:draft"},
		{"publish", func() error { r.pub(t, ws, cur()); return nil }, "kb_article.published,kb_article.status_changed:published"},
		{"mark reviewed", func() error { _, err := r.svc.MarkReviewed(r.ctx, internal(ws), tr()); return err }, "kb_article.updated"},
		{"unpublish", func() error { _, err := r.svc.Unpublish(r.ctx, internal(ws), tr()); return err }, "kb_article.status_changed:draft,kb_article.unpublished"},
		{"schedule", func() error {
			_, err := r.svc.Publish(r.ctx, internal(ws), article.PublishInput{ID: a.ID, ExpectedVersion: cur().Version, PublishAt: &at})
			return err
		}, "kb_article.publish_scheduled"},
		{"cancel", func() error {
			_, err := r.svc.CancelSchedule(r.ctx, internal(ws), article.CancelScheduleInput{ID: a.ID})
			return err
		}, ""},
		{"archive", func() error { _, err := r.svc.Archive(r.ctx, internal(ws), tr()); return err }, "kb_article.status_changed:archived"},
	}
	prev := map[string]int{}
	for _, s := range steps {
		must(t, s.do())
		now := r.events(t, ws)
		if got := strings.Join(delta(prev, now), ","); got != s.want {
			t.Errorf("%s staged %q, want %q", s.name, got, s.want)
		}
		prev = now
	}
	for _, c := range []struct {
		reason string
		want   int
	}{{"submit_review", 1}, {"review_approve", 1}, {"publish", 1}, {"mark_reviewed", 1}, {"unpublish", 1}, {"schedule", 1}, {"schedule_cancel", 1}, {"archive", 1}} {
		if n := r.count(t, ws, `SELECT count(*) FROM audit_log WHERE workspace_id = $1 AND metadata->>'reason' = $2 AND level = 'log'`, ws, c.reason); n != c.want {
			t.Errorf("audit rows %s = %d, want %d", c.reason, n, c.want)
		}
	}
}

// A failed writer stages nothing: the events and the audit rows live in the transaction that rolls back.
func TestAFailedWriterStagesNoEventAndNoAudit(t *testing.T) {
	ws := uid("inv-fail")
	r := newRig(t, ws)
	a := r.create(t, ws, article.CreateInput{Title: "Empty"})
	before := r.count(t, ws, `SELECT count(*) FROM audit_log WHERE workspace_id = $1`, ws)
	if _, err := r.svc.Publish(r.ctx, internal(ws), article.PublishInput{ID: a.ID, ExpectedVersion: a.Version}); code(err) != "gate_failed" {
		t.Fatalf("%v", err)
	}
	if _, err := r.svc.Unpublish(r.ctx, internal(ws), article.TransitionInput{ID: a.ID, ExpectedVersion: a.Version}); code(err) != article.CodeInvalidState {
		t.Fatalf("%v", err)
	}
	if got := r.count(t, ws, `SELECT count(*) FROM audit_log WHERE workspace_id = $1`, ws); got != before {
		t.Fatalf("audit rows %d -> %d", before, got)
	}
	if got := r.events(t, ws); len(got) != 0 {
		t.Fatalf("events %v", got)
	}
}

// The payload of kb_article.published and kb_article.unpublished never names an internal article, and a customers article only to staff
// plus the customer flag (P1-7).
func TestPublishedEventKeepsInternalTitlesOut(t *testing.T) {
	ws := uid("inv-title")
	r := newRig(t, ws)
	r.pub(t, ws, r.ready(t, ws, "Secret plan", kb.AudienceInternal, nil))
	for _, e := range r.envelopes(t, ws, "kb_article.published") {
		if e.Visibility != "internal" || e.Payload.After || e.Payload.Article["title"] != nil {
			t.Fatalf("%+v", e)
		}
	}
	c := r.cat(t, ws, "Pub", kb.AudiencePublic, nil)
	r.pub(t, ws, r.ready(t, ws, "Open one", kb.AudiencePublic, &c))
	got := r.envelopes(t, ws, "kb_article.published")
	if len(got) != 2 || got[1].Visibility != "customer" || !got[1].Payload.After || got[1].Payload.Article["title"] != "Open one" {
		t.Fatalf("%+v", got)
	}
}
