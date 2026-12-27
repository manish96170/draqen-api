//go:build dbtest

package category_test

import (
	"testing"

	"github.com/manish96170/draqen-api/internal/kb"
	"github.com/manish96170/draqen-api/internal/kb/category"
	"github.com/manish96170/draqen-api/internal/kb/scopes"
)

func TestSetScopesReplacesByDiffAndLabelsTheAnswer(t *testing.T) {
	ws := wsID("sc-diff")
	r := newRig(t, ws)
	r.seedScopes(t, ws)
	c := r.scopedCat(t, ws, "Cat A", nil)
	one := r.mustScopes(t, ws, c, cust(ws, "1"), tier(ws, "1"), cust(ws, "1"))
	if one.Version != c.Version+1 || len(one.Scopes) != 2 || r.rows(t, ws, c.ID) != 2 {
		t.Fatalf("v%d scopes %+v", one.Version, one.Scopes)
	}
	for _, s := range one.Scopes {
		if s.Label == "" {
			t.Fatalf("no label: %+v", s)
		}
	}
	keep := r.count(t, ws, `SELECT count(*) FROM kb_audience_scopes WHERE target_id = $1 AND scope_id = $2`, c.ID, cust(ws, "1").ID)
	two := r.mustScopes(t, ws, one.Category, cust(ws, "1"), cust(ws, "2"))
	if two.Version != one.Version+1 || r.rows(t, ws, c.ID) != 2 || keep != 1 {
		t.Fatalf("v%d rows %d", two.Version, r.rows(t, ws, c.ID))
	}
	if r.count(t, ws, `SELECT count(*) FROM kb_audience_scopes WHERE target_id = $1 AND scope_id = $2`, c.ID, cust(ws, "1").ID) != 1 {
		t.Fatal("the unchanged row must stay")
	}
	clear := r.mustScopes(t, ws, two.Category)
	if clear.Scopes == nil || len(clear.Scopes) != 0 || r.rows(t, ws, c.ID) != 0 {
		t.Fatalf("clear: %+v", clear.Scopes)
	}
}

func TestSetScopesUnchangedListWritesAndEmitsNothing(t *testing.T) {
	ws := wsID("sc-noop")
	r := newRig(t, ws)
	r.seedScopes(t, ws)
	a := r.mustScopes(t, ws, r.scopedCat(t, ws, "Cat A", nil), cust(ws, "1"))
	before := r.events(t, ws, "kb_category.updated")
	again := r.mustScopes(t, ws, a.Category, cust(ws, "1"))
	if again.Version != a.Version || r.events(t, ws, "kb_category.updated") != before {
		t.Fatalf("version %d, events %d", again.Version, r.events(t, ws, "kb_category.updated"))
	}
	empty := r.mustScopes(t, ws, r.scopedCat(t, ws, "Cat B", nil))
	if empty.Version != 1 {
		t.Fatalf("an empty list on an unscoped category bumped the version: %d", empty.Version)
	}
}

func TestSetScopesStagesOneStaffEventAndAnAuditRowWithCountsOnly(t *testing.T) {
	ws := wsID("sc-event")
	r := newRig(t, ws)
	r.seedScopes(t, ws)
	c := r.scopedCat(t, ws, "Cat A", nil)
	before := r.events(t, ws, "kb_category.updated")
	out := r.mustScopes(t, ws, c, cust(ws, "1"), tier(ws, "2"))
	if r.events(t, ws, "kb_category.updated") != before+1 {
		t.Fatal("one kb_category.updated per change")
	}
	ev := r.envelopes(t, ws, "kb_category.updated")
	last := ev[len(ev)-1]
	if last.Visibility != "internal" || len(last.Audience.Customers) != 0 || !last.Audience.Internal || last.Payload.Category.Version != out.Version {
		t.Fatalf("a scope change is staff only: %+v", last)
	}
	for q, want := range map[string]int{
		`SELECT count(*) FROM outbox WHERE type = 'kb_category.updated' AND envelope #>> '{payload,changed,0}' = 'audience_scopes'`:                                                        1,
		`SELECT count(*) FROM outbox WHERE type = 'kb_category.updated' AND envelope #>> '{payload,scopes_changed,added}' = '2' AND envelope #>> '{payload,scopes_changed,removed}' = '0'`: 1,
		`SELECT count(*) FROM audit_log WHERE metadata->>'reason' = 'scopes' AND level = 'log'`:                                                                                            1,
	} {
		if n := r.ownerInt(t, ws, q); n != want {
			t.Fatalf("%s: %d", q, n)
		}
	}
	for _, id := range []string{cust(ws, "1").ID.String(), tier(ws, "2").ID.String()} {
		if n := r.ownerInt(t, ws, `SELECT count(*) FROM audit_log WHERE metadata::text LIKE '%' || $1 || '%'`, id) +
			r.ownerInt(t, ws, `SELECT count(*) FROM outbox WHERE envelope::text LIKE '%' || $1 || '%'`, id); n != 0 {
			t.Fatal("a scope id left the table")
		}
	}
}

func TestSetScopesNeedsTheCustomersAudienceForANonEmptyListAndKeepsRowsWhenItLeaves(t *testing.T) {
	ws := wsID("sc-aud")
	r := newRig(t, ws)
	r.seedScopes(t, ws)
	for _, aud := range []kb.Audience{kb.AudienceInternal, kb.AudiencePublic} {
		c := r.createAs(t, ws, "Cat "+string(aud), aud, nil)
		if _, err := r.setScopes(ws, c, cust(ws, "1")); code(err) != kb.CodeScopesNeedCustomers {
			t.Fatalf("%s: %v", aud, err)
		}
		if out, err := r.setScopes(ws, c); err != nil || out.Version != c.Version || r.rows(t, ws, c.ID) != 0 {
			t.Fatalf("%s: an empty list is a no-op: %v", aud, err)
		}
	}
	c := r.mustScopes(t, ws, r.scopedCat(t, ws, "Left cat", nil), cust(ws, "1"))
	b, err := r.svc.Update(r.ctx, actor(ws), category.UpdateInput{ID: c.ID, ExpectedVersion: c.Version, Audience: ptr(kb.AudienceInternal)})
	if err != nil || r.rows(t, ws, c.ID) != 1 {
		t.Fatalf("%v rows %d", err, r.rows(t, ws, c.ID))
	}
	if _, err = r.setScopes(ws, b, cust(ws, "2")); code(err) != kb.CodeScopesNeedCustomers {
		t.Fatalf("%v", err)
	}
	if out, err := r.setScopes(ws, b); err != nil || r.rows(t, ws, c.ID) != 1 || out.Version != b.Version {
		t.Fatalf("an empty list on a non-customers audience keeps the stored rows: %v", err)
	}
}

func TestSetScopesVersionAndMissingCategory(t *testing.T) {
	ws := wsID("sc-ver")
	r := newRig(t, ws)
	r.seedScopes(t, ws)
	c := r.scopedCat(t, ws, "Cat A", nil)
	stale := c
	r.mustScopes(t, ws, c, cust(ws, "1"))
	if _, err := r.setScopes(ws, stale, cust(ws, "2")); code(err) != "conflict" || r.rows(t, ws, c.ID) != 1 {
		t.Fatalf("stale: %v", err)
	}
	if _, err := r.svc.SetScopes(r.ctx, actor(ws), category.ScopesInput{ID: c.ID, ExpectedVersion: -1}); code(err) != "invalid" {
		t.Fatalf("negative version: %v", err)
	}
	cur := r.version(t, ws, c.ID)
	out, err := r.svc.SetScopes(r.ctx, actor(ws), category.ScopesInput{ID: c.ID, Scopes: refs(cust(ws, "2"))})
	if err != nil || out.Version != cur+1 {
		t.Fatalf("version 0 skips the check: %v", err)
	}
	if _, err = r.svc.SetScopes(r.ctx, actor(ws), category.ScopesInput{ID: sid(ws, "nope")}); code(err) != "not_found" {
		t.Fatalf("missing: %v", err)
	}
	r.owner(t, ws, `UPDATE kb_categories SET deleted_at = now() WHERE id = '`+c.ID.String()+`'`)
	if _, err = r.setScopes(ws, out.Category); code(err) != "not_found" {
		t.Fatalf("deleted: %v", err)
	}
}

func TestSetScopesNeedsKbCategoryManageBeforeAnythingIsRead(t *testing.T) {
	ws := wsID("sc-authz")
	r := newRig(t, ws)
	r.seedScopes(t, ws)
	c := r.scopedCat(t, ws, "Cat A", nil)
	r.auth.DenyAtoms(category.AtomManage)
	bad := [][]scopes.Ref{refs(cust(ws, "1")), refs(scopes.Ref{Type: "bogus", ID: sid(ws, "x")}), nil}
	for _, b := range bad {
		if _, err := r.setScopes(ws, c, b...); code(err) != "forbidden" {
			t.Fatalf("%v", err)
		}
	}
	if _, err := r.svc.SetScopes(r.ctx, actor(ws), category.ScopesInput{ID: sid(ws, "nope")}); code(err) != "forbidden" {
		t.Fatalf("403 before the lookup: %v", err)
	}
	if r.rows(t, ws, c.ID) != 0 || r.version(t, ws, c.ID) != c.Version {
		t.Fatal("nothing written")
	}
}
