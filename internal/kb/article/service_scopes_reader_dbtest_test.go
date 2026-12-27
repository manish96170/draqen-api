//go:build dbtest

package article_test

import (
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/kb"
	"github.com/manish96170/draqen-api/internal/kb/article"
)

func (r *rig) sees(ws, id uuid.UUID, n int) bool {
	a, err := r.svc.Get(r.ctx, customer(ws, n), article.GetQuery{ID: id})
	return err == nil && a.ID == id
}

// A scope change of a PUBLISHED customers article narrows or widens what customers read at once, but only inside the category chain (RULE-3:
// the article scopes AND the scopes of every customers category above it): an article scope can never open what the category closes. The
// event says customers could read the article before and after (the fan-out expands the scope), and there is no site bump (RULE-6).
func TestSetScopesOnAPublishedArticleStaysInsideTheCategoryChain(t *testing.T) {
	ws := uid("sc-reader")
	r := newRig(t, ws)
	r.owner(t, ws, `INSERT INTO kb_sites (id, workspace_id, public_slug, is_public_enabled) VALUES (gen_random_uuid(), ':WS:', 'site-sc', true)`)
	cat := r.cat(t, ws, "Cust", kb.AudienceCustomers, nil)
	a := r.pub(t, ws, r.ready(t, ws, "A", kb.AudienceCustomers, &cat))
	site := func() int { return r.count(t, ws, `SELECT content_version FROM kb_sites`) }
	v0 := site()
	if !r.sees(ws, a.ID, 1) || !r.sees(ws, a.ID, 2) {
		t.Fatal("an unscoped article is read by every customer")
	}
	a = r.mustScopes(t, ws, a, cust(ws, "1"))
	if !r.sees(ws, a.ID, 1) || r.sees(ws, a.ID, 2) || r.sees(ws, a.ID, 3) {
		t.Fatal("the customer scope narrows")
	}
	a = r.mustScopes(t, ws, a, tier(ws, "2"))
	if r.sees(ws, a.ID, 1) || r.sees(ws, a.ID, 2) || !r.sees(ws, a.ID, 3) {
		t.Fatal("the tier scope matches the customer of the tier")
	}
	r.owner(t, ws, `INSERT INTO kb_audience_scopes (id, workspace_id, target_type, target_id, scope_type, scope_id)
  VALUES (gen_random_uuid(), ':WS:', 'category', '`+cat.ID.String()+`', 'customer', '`+uid("c1/"+ws.String()).String()+`')`)
	a = r.mustScopes(t, ws, a, cust(ws, "1"), cust(ws, "2"), tier(ws, "2"))
	if !r.sees(ws, a.ID, 1) || r.sees(ws, a.ID, 2) || r.sees(ws, a.ID, 3) {
		t.Fatal("widening the article beyond its category scopes opens nothing: the chain still decides")
	}
	a = r.mustScopes(t, ws, a)
	if !r.sees(ws, a.ID, 1) || r.sees(ws, a.ID, 2) {
		t.Fatal("clearing the article scopes falls back to the category scopes")
	}
	if site() != v0 {
		t.Fatal("scopes exist only on audience customers: the public site is not touched")
	}
	ev := r.envelopes(t, ws, "kb_article.updated")
	if last := ev[len(ev)-1]; !last.Payload.Before || !last.Payload.After || last.Visibility != "customer" || len(last.Audience.Customers) != 0 {
		t.Fatalf("%+v", last)
	}
}
