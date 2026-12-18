//go:build dbtest

package category_test

import (
	"testing"

	"github.com/manish96170/draqen-api/internal/kb"
	"github.com/manish96170/draqen-api/internal/kb/category"
)

func TestNarrowingBelowPublishedArticlesIsRefused(t *testing.T) {
	ws := wsID("rule4")
	r := newRig(t, ws)
	c := r.create(t, ws, "Pub", nil)
	seedArticle(t, r, ws, c.ID, "p1", "public", "published")
	seedArticle(t, r, ws, c.ID, "draft1", "public", "draft")
	for _, aud := range []kb.Audience{kb.AudienceCustomers, kb.AudienceInternal} {
		a := aud
		if _, err := r.svc.Update(r.ctx, actor(ws), category.UpdateInput{ID: c.ID, ExpectedVersion: 1, Audience: &a}); code(err) != category.CodeAudienceNarrower {
			t.Fatalf("narrow to %s: %v", aud, err)
		}
	}
	w := kb.AudiencePublic
	if out, err := r.svc.Update(r.ctx, actor(ws), category.UpdateInput{ID: c.ID, ExpectedVersion: 1, Audience: &w, Name: ptr("Renamed")}); err != nil || out.Version != 2 {
		t.Fatalf("same audience: %v", err)
	}
	free := r.create(t, ws, "Free", nil)
	seedArticle(t, r, ws, free.ID, "i1", "internal", "published")
	in := kb.AudienceInternal
	if out, err := r.svc.Update(r.ctx, actor(ws), category.UpdateInput{ID: free.ID, ExpectedVersion: 1, Audience: &in}); err != nil || out.Audience != in {
		t.Fatalf("narrowing without a conflict: %+v %v", out, err)
	}
	wide := kb.AudienceCustomers
	if out, err := r.svc.Update(r.ctx, actor(ws), category.UpdateInput{ID: free.ID, ExpectedVersion: 2, Audience: &wide}); err != nil || out.Audience != wide {
		t.Fatalf("widening: %+v %v", out, err)
	}
}

func TestExpectedVersionIsRequired(t *testing.T) {
	ws := wsID("ver")
	r := newRig(t, ws)
	c := r.create(t, ws, "V", nil)
	if _, err := r.svc.Update(r.ctx, actor(ws), category.UpdateInput{ID: c.ID, Name: ptr("x")}); code(err) != "required" {
		t.Fatalf("missing version: %v", err)
	}
	if _, err := r.svc.Update(r.ctx, actor(ws), category.UpdateInput{ID: c.ID, ExpectedVersion: 9, Name: ptr("x")}); code(err) != "conflict" {
		t.Fatalf("stale version: %v", err)
	}
	if _, err := r.svc.Move(r.ctx, actor(ws), category.MoveInput{ID: c.ID, ExpectedVersion: -1}); err == nil {
		t.Fatal("negative version accepted")
	}
}
