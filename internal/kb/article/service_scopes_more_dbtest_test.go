//go:build dbtest

package article_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/kb"
	"github.com/manish96170/draqen-api/internal/kb/article"
	"github.com/manish96170/draqen-api/internal/kb/scopes"
	"github.com/manish96170/draqen-api/internal/platform/apperr"
)

// Point 1: the shape of the list is read after 404, 403 and 409, so an unauthorised caller learns nothing from it.
func TestSetScopesChecksTheShapeAfterPermissionAndVersion(t *testing.T) {
	r, ws := realRig(t, "sc-order", personas())
	a, err := r.svc.Create(r.ctx, as(ws, "author1"), article.CreateInput{Title: "A", Audience: kb.AudienceCustomers})
	if err != nil {
		t.Fatal(err)
	}
	bad := []scopes.Ref{{Type: "group", ID: uuid.New()}}
	if _, err = r.svc.SetScopes(r.ctx, as(ws, "author1"), article.ScopesInput{ID: a.ID, ExpectedVersion: a.Version, Scopes: bad}); code(err) != "forbidden" {
		t.Fatalf("403 before the shape: %v", err)
	}
	if _, err = r.svc.SetScopes(r.ctx, as(ws, "pub"), article.ScopesInput{ID: a.ID, ExpectedVersion: 99, Scopes: bad}); code(err) != "conflict" {
		t.Fatalf("409 before the shape: %v", err)
	}
	if _, err = r.svc.SetScopes(r.ctx, as(ws, "pub"), article.ScopesInput{ID: a.ID, ExpectedVersion: a.Version, Scopes: bad}); code(err) != "invalid" {
		t.Fatalf("shape: %v", err)
	}
}

// Point 3: a kb.publish-only actor gets the scopes in the answer; a 409 body carries none.
func TestSetScopesAnswerCarriesTheScopesToAPublisherAndTheConflictDoesNot(t *testing.T) {
	r, ws := realRig(t, "sc-answer", personas())
	a, err := r.svc.Create(r.ctx, as(ws, "author1"), article.CreateInput{Title: "A", Audience: kb.AudienceCustomers})
	if err != nil {
		t.Fatal(err)
	}
	out, err := r.svc.SetScopes(r.ctx, as(ws, "pub"), article.ScopesInput{ID: a.ID, ExpectedVersion: a.Version, Scopes: refsOf(cust(ws, "1"))})
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(out)
	if !strings.Contains(string(b), `"audience_scopes":[{`) || !strings.Contains(string(b), `"label":"c1"`) {
		t.Fatalf("%s", b)
	}
	_, err = r.svc.SetScopes(r.ctx, as(ws, "pub"), article.ScopesInput{ID: a.ID, ExpectedVersion: a.Version, Scopes: refsOf(cust(ws, "2"))})
	ae, _ := err.(*apperr.Error)
	if ae == nil {
		t.Fatalf("%v", err)
	}
	cb, _ := json.Marshal(ae)
	if strings.Contains(string(cb), "audience_scopes") {
		t.Fatalf("a 409 body has no scopes: %s", cb)
	}
}

// Point 2: the event is staff only: a customer who loses access gets no envelope with the title or path.
func TestSetScopesEventIsStaffOnly(t *testing.T) {
	ws := uid("sc-staff")
	r := newRig(t, ws)
	cat := r.cat(t, ws, "Cust", kb.AudienceCustomers, nil)
	a := r.pub(t, ws, r.ready(t, ws, "Secret title", kb.AudienceCustomers, &cat))
	r.mustScopes(t, ws, a, cust(ws, "1"))
	ev := r.envelopes(t, ws, "kb_article.updated")
	last := ev[len(ev)-1]
	if last.Visibility != "internal" || len(last.Audience.Customers) != 0 {
		t.Fatalf("%+v", last)
	}
	if n := r.count(t, ws, `SELECT count(*) FROM outbox WHERE type = 'kb_article.updated' AND envelope::text LIKE '%Secret title%' AND envelope->>'visibility' <> 'internal'`); n != 0 {
		t.Fatal("a customer envelope carries the title")
	}
}

// Point 5: no name of a deleted or merged-away customer in the labels; an archived tier keeps its label.
func TestSetScopesLabelsHideDeletedAndMergedCustomers(t *testing.T) {
	ws := uid("sc-labels")
	r := newRig(t, ws)
	a := r.mustScopes(t, ws, r.scoped(t, ws, "A"), cust(ws, "1"), cust(ws, "2"), tier(ws, "1"))
	r.owner(t, ws, `UPDATE customers SET deleted_at = now() WHERE id = '`+cust(ws, "1").ID.String()+`';
UPDATE customers SET merged_into_customer_id = '`+cust(ws, "3").ID.String()+`' WHERE id = '`+cust(ws, "2").ID.String()+`';
UPDATE customer_tiers SET archived_at = now() WHERE id = '`+tier(ws, "1").ID.String()+`'`)
	out := r.mustScopes(t, ws, a, cust(ws, "1"), cust(ws, "2"), tier(ws, "1"))
	for _, s := range out.Scopes {
		switch s.ScopeType {
		case kb.ScopeCustomer:
			if s.Label != "" {
				t.Fatalf("label of a gone customer: %+v", s)
			}
		default:
			if s.Label != "T1" {
				t.Fatalf("archived tier label: %+v", s)
			}
		}
	}
}

// Point 6: a unique violation of the scope rows (a writer outside the article lock) retries the transaction instead of answering 500.
func TestSetScopesRetriesAUniqueViolation(t *testing.T) {
	ws := uid("sc-retry")
	r := newRig(t, ws)
	a := r.scoped(t, ws, "A")
	fired := false
	s, err := article.New(r.h, r.auth, article.PgStore{}, func() uuid.UUID {
		if !fired { // after Apply read the rows, before it inserts: a writer outside the article lock inserts the same scope
			fired = true
			r.owner(t, ws, `INSERT INTO kb_audience_scopes (id, workspace_id, target_type, target_id, scope_type, scope_id)
VALUES (gen_random_uuid(), ':WS:', 'article', '`+a.ID.String()+`', 'customer', '`+cust(ws, "1").ID.String()+`')`)
		}
		return uuid.New()
	}, r.ring, article.PublishDeps{Settings: article.StaticSettings{}, Entitlements: article.AllowAll{}, URLs: article.PathURLs{}, Reviewers: article.StaticReviewers{}})
	if err != nil {
		t.Fatal(err)
	}
	out, err := s.SetScopes(r.ctx, internal(ws), article.ScopesInput{ID: a.ID, ExpectedVersion: a.Version, Scopes: refsOf(cust(ws, "1"))})
	if err != nil || len(out.Scopes) != 1 || r.rows(t, ws, a.ID) != 1 || !fired {
		t.Fatalf("%v %+v", err, out)
	}
}
