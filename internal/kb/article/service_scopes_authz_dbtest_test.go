//go:build dbtest

package article_test

import (
	"testing"

	"github.com/manish96170/draqen-api/internal/kb"
	"github.com/manish96170/draqen-api/internal/kb/article"
)

func TestSetScopesNeedsKbPublishAndHidesNothingFromTheUnauthorised(t *testing.T) {
	r, ws := realRig(t, "sc-authz", personas())
	a, err := r.svc.Create(r.ctx, as(ws, "author1"), article.CreateInput{Title: "A", Audience: kb.AudienceCustomers})
	if err != nil {
		t.Fatal(err)
	}
	in := article.ScopesInput{ID: a.ID, ExpectedVersion: a.Version, Scopes: nil}
	for _, tag := range []string{"author1", "reader", "del", "catmgr", "cust1"} {
		if _, err := r.svc.SetScopes(r.ctx, as(ws, tag), in); code(err) != "forbidden" {
			t.Fatalf("%s: %v", tag, err)
		}
	}
	// KB-06 order: 404 for a missing article, then 403; the list is never read before the permission
	missing := article.ScopesInput{ID: uid("nope"), ExpectedVersion: 1, Scopes: nil}
	if _, err := r.svc.SetScopes(r.ctx, as(ws, "author1"), missing); code(err) != "not_found" {
		t.Fatalf("missing id (a deleted or missing article is 404 before the permission, as in KB-06): %v", err)
	}
	out, err := r.svc.SetScopes(r.ctx, as(ws, "pub"), article.ScopesInput{ID: a.ID, ExpectedVersion: a.Version, Scopes: refsOf(cust(ws, "1"))})
	if err != nil {
		t.Fatalf("kb.publish sets the scopes of a draft: %v", err)
	}
	if out.ID != a.ID {
		t.Fatalf("%+v", out)
	}
	if _, err := r.svc.SetScopes(r.ctx, as(ws, "pub"), missing); code(err) != "not_found" {
		t.Fatalf("missing id for a publisher: %v", err)
	}
}

func TestSetScopesNeedsThePlan(t *testing.T) {
	ws := uid("sc-plan")
	r := newRig(t, ws)
	a := r.scoped(t, ws, "A")
	s := r.withStore(t, r.auth, article.AllowAll{Deny: []string{article.FeatureKB}}, article.PgStore{})
	if _, err := s.SetScopes(r.ctx, internal(ws), article.ScopesInput{ID: a.ID, ExpectedVersion: a.Version}); code(err) != "entitlement_required" {
		t.Fatalf("%v", err)
	}
}
