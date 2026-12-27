//go:build dbtest

package article_test

import (
	"testing"
	"time"

	"github.com/manish96170/draqen-api/internal/kb"
	"github.com/manish96170/draqen-api/internal/kb/article"
)

// Point 3: unpublish, archive, schedule and restore against SetScopes, both orders by the row lock: one consistent end state, no deadlock.
func TestScopesAgainstTheStatusWriters(t *testing.T) {
	l := newLockRig(t, "sc-status")
	r, ws := l.r, l.ws
	cat := r.cat(t, ws, "Cust", kb.AudienceCustomers, nil)
	mk := func(title string, pub bool) article.Article {
		a := r.ready(t, ws, title, kb.AudienceCustomers, &cat)
		if pub {
			a = r.pub(t, ws, a)
		}
		return a
	}
	put := func(a article.Article) func() error {
		return func() error { _, err := r.setScopes(ws, a, cust(ws, "1")); return err }
	}
	un, ar, sc := mk("Un", true), mk("Ar", false), mk("Sc", false)
	at := time.Now().Add(48 * time.Hour)
	cases := []struct {
		name string
		a    article.Article
		op   func() error
		st   string
	}{
		{"unpublish", un, func() error {
			_, e := r.svc.Unpublish(r.ctx, internal(ws), article.TransitionInput{ID: un.ID, ExpectedVersion: un.Version})
			return e
		}, "draft"},
		{"archive", ar, func() error {
			_, e := r.svc.Archive(r.ctx, internal(ws), article.TransitionInput{ID: ar.ID, ExpectedVersion: ar.Version})
			return e
		}, "archived"},
		{"schedule", sc, func() error {
			_, e := r.svc.Publish(r.ctx, internal(ws), article.PublishInput{ID: sc.ID, ExpectedVersion: sc.Version, PublishAt: &at})
			return e
		}, "draft"},
	}
	for _, c := range cases {
		ea, eb := l.both(t, c.a.ID, put(c.a), c.op)
		if (ea == nil) == (eb == nil) || code(firstNonNil(ea, eb)) != "conflict" {
			t.Fatalf("%s: one wins, the other is the 409 of the version: %v / %v", c.name, ea, eb)
		}
		if got := r.status(t, ws, c.a.ID); (eb == nil) != (got == c.st) && c.name != "schedule" {
			t.Fatalf("%s: status %s with %v", c.name, got, eb)
		}
	}
	del := mk("Rs", false)
	must(t, r.svc.Delete(r.ctx, internal(ws), article.DeleteInput{ID: del.ID, ExpectedVersion: del.Version}))
	if _, err := r.setScopes(ws, del, cust(ws, "1")); code(err) != "not_found" {
		t.Fatalf("scopes of a deleted article: %v", err)
	}
	res, err := r.svc.Restore(r.ctx, internal(ws), article.RestoreInput{ID: del.ID, ExpectedVersion: del.Version + 1})
	if err != nil {
		t.Fatal(err)
	}
	r.mustScopes(t, ws, res, cust(ws, "1"))
}
