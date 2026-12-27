//go:build dbtest

package article_test

import (
	"strconv"
	"testing"

	"github.com/manish96170/draqen-api/internal/kb"
	"github.com/manish96170/draqen-api/internal/kb/article"
)

func TestSetScopesReplacesByDiffAndLabelsTheAnswer(t *testing.T) {
	ws := uid("sc-diff")
	r := newRig(t, ws)
	a := r.scoped(t, ws, "A")
	one := r.mustScopes(t, ws, a, cust(ws, "1"), tier(ws, "1"), cust(ws, "1"))
	if one.Version != a.Version+1 || len(one.Scopes) != 2 || r.rows(t, ws, a.ID) != 2 {
		t.Fatalf("v%d scopes %+v", one.Version, one.Scopes)
	}
	for _, s := range one.Scopes {
		if s.Label == "" {
			t.Fatalf("no label: %+v", s)
		}
	}
	keep := r.count(t, ws, `SELECT count(*) FROM kb_audience_scopes WHERE target_id = $1 AND scope_type = 'customer'`, a.ID)
	two := r.mustScopes(t, ws, one, cust(ws, "1"), cust(ws, "2"))
	if two.Version != one.Version+1 || r.rows(t, ws, a.ID) != 2 || keep != 1 {
		t.Fatalf("v%d rows %d", two.Version, r.rows(t, ws, a.ID))
	}
	if n := r.count(t, ws, `SELECT count(*) FROM kb_audience_scopes WHERE target_id = $1 AND scope_id = $2`, a.ID, cust(ws, "1").ID); n != 1 {
		t.Fatal("the unchanged row must stay")
	}
	clear := r.mustScopes(t, ws, two)
	if clear.Scopes == nil || len(clear.Scopes) != 0 || r.rows(t, ws, a.ID) != 0 {
		t.Fatalf("clear: %+v", clear.Scopes)
	}
}

func TestSetScopesUnchangedListWritesAndEmitsNothing(t *testing.T) {
	ws := uid("sc-noop")
	r := newRig(t, ws)
	a := r.mustScopes(t, ws, r.scoped(t, ws, "A"), cust(ws, "1"))
	before := r.events(t, ws)
	again := r.mustScopes(t, ws, a, cust(ws, "1"))
	if again.Version != a.Version || len(delta(before, r.events(t, ws))) != 0 {
		t.Fatalf("version %d, events %v", again.Version, delta(before, r.events(t, ws)))
	}
	empty := r.mustScopes(t, ws, r.scoped(t, ws, "B"))
	if empty.Version != 1 {
		t.Fatalf("an empty list on an unscoped article bumped the version: %d", empty.Version)
	}
}

func TestSetScopesStagesOneEventAndAnAuditRowWithCountsOnly(t *testing.T) {
	ws := uid("sc-event")
	r := newRig(t, ws)
	a := r.scoped(t, ws, "A")
	before := r.events(t, ws)
	out := r.mustScopes(t, ws, a, cust(ws, "1"), tier(ws, "2"))
	if got := delta(before, r.events(t, ws)); len(got) != 1 || got[0] != "kb_article.updated" {
		t.Fatalf("events %v", got)
	}
	ev := r.envelopes(t, ws, "kb_article.updated")
	last := ev[len(ev)-1]
	if len(last.Payload.Changed) != 1 || last.Payload.Changed[0] != "audience_scopes" || last.Payload.Before || last.Payload.After || len(last.Audience.Customers) != 0 {
		t.Fatalf("%+v", last)
	}
	if n := r.count(t, ws, `SELECT count(*) FROM outbox WHERE type = 'kb_article.updated' AND envelope->>'idempotency_key' LIKE '%' || $1`, out.ID.String()+":"+strconv.Itoa(out.Version)); n != 1 {
		t.Fatalf("idempotency key by version: %d", n)
	}
	if n := r.count(t, ws, `SELECT count(*) FROM audit_log WHERE metadata->>'reason' = 'scopes' AND level = 'log'`); n != 1 {
		t.Fatalf("audit rows %d", n)
	}
	if n := r.count(t, ws, `SELECT count(*) FROM outbox WHERE type = 'kb_article.updated' AND envelope #>> '{payload,scopes_changed,added}' = '2' AND envelope #>> '{payload,scopes_changed,removed}' = '0'`); n != 1 {
		t.Fatalf("counts in the payload: %d", n)
	}
	for _, id := range []string{cust(ws, "1").ID.String(), tier(ws, "2").ID.String()} {
		if n := r.count(t, ws, `SELECT count(*) FROM audit_log WHERE metadata::text LIKE '%' || $1 || '%'`, id) + r.count(t, ws, `SELECT count(*) FROM outbox WHERE envelope::text LIKE '%' || $1 || '%'`, id); n != 0 {
			t.Fatal("a scope id left the table")
		}
	}
}

func TestSetScopesNeedsTheCustomersAudienceForANonEmptyList(t *testing.T) {
	ws := uid("sc-aud")
	r := newRig(t, ws)
	for _, aud := range []kb.Audience{kb.AudienceInternal, kb.AudiencePublic} {
		cat := r.cat(t, ws, "Cat "+string(aud), kb.AudiencePublic, nil)
		a := r.create(t, ws, article.CreateInput{Title: "A " + string(aud), Audience: aud, CategoryID: &cat.ID})
		if _, err := r.setScopes(ws, a, cust(ws, "1")); code(err) != kb.CodeScopesNeedCustomers {
			t.Fatalf("%s: %v", aud, err)
		}
		out, err := r.setScopes(ws, a)
		if err != nil || out.Version != a.Version || r.rows(t, ws, a.ID) != 0 {
			t.Fatalf("%s: an empty list is a no-op: %v", aud, err)
		}
	}
}

func TestSetScopesKeepsTheRowsWhenTheAudienceLeavesCustomers(t *testing.T) {
	ws := uid("sc-leave")
	r := newRig(t, ws)
	a := r.mustScopes(t, ws, r.scoped(t, ws, "A"), cust(ws, "1"))
	b, err := r.svc.Update(r.ctx, internal(ws), article.UpdateInput{ID: a.ID, ExpectedVersion: a.Version, Audience: ptr(kb.AudienceInternal)})
	if err != nil || r.rows(t, ws, a.ID) != 1 {
		t.Fatalf("%v rows %d", err, r.rows(t, ws, a.ID))
	}
	if _, err = r.setScopes(ws, b, cust(ws, "2")); code(err) != kb.CodeScopesNeedCustomers {
		t.Fatalf("%v", err)
	}
	if out, err := r.setScopes(ws, b); err != nil || r.rows(t, ws, a.ID) != 1 || out.Version != b.Version {
		t.Fatalf("an empty list on a non-customers audience is a no-op that keeps the rows: %v", err)
	}
}

func TestSetScopesRequiresAFreshVersionAndFindsTheArticle(t *testing.T) {
	ws := uid("sc-ver")
	r := newRig(t, ws)
	a := r.scoped(t, ws, "A")
	r.mustScopes(t, ws, a, cust(ws, "1"))
	if _, err := r.setScopes(ws, a, cust(ws, "2")); code(err) != "conflict" {
		t.Fatalf("stale: %v", err)
	}
	if _, err := r.svc.SetScopes(r.ctx, internal(ws), article.ScopesInput{ID: a.ID}); code(err) != "required" {
		t.Fatalf("no version: %v", err)
	}
	if err := r.svc.Delete(r.ctx, internal(ws), article.DeleteInput{ID: a.ID, ExpectedVersion: a.Version + 1}); err != nil {
		t.Fatal(err)
	}
	if _, err := r.svc.SetScopes(r.ctx, internal(ws), article.ScopesInput{ID: a.ID, ExpectedVersion: a.Version + 2}); code(err) != "not_found" {
		t.Fatalf("deleted: %v", err)
	}
	if _, err := r.svc.SetScopes(r.ctx, internal(ws), article.ScopesInput{ID: uid("nope"), ExpectedVersion: 1}); code(err) != "not_found" {
		t.Fatalf("missing: %v", err)
	}
}
