//go:build dbtest

package category_test

import (
	"encoding/json"
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/kb"
	"github.com/manish96170/draqen-api/internal/kb/scopes"
	"github.com/manish96170/draqen-api/internal/platform/apperr"
)

func body(t *testing.T, err error) string {
	t.Helper()
	var ae *apperr.Error
	if !errors.As(err, &ae) {
		t.Fatalf("not an app error: %v", err)
	}
	b, _ := json.Marshal(ae.Fields)
	return string(b)
}

// Every unusable id answers the same 422 naming only the index: unknown, other workspace, deleted, merged away, archived tier.
func TestSetScopesAnswersOneGenericBodyForEveryBadId(t *testing.T) {
	wa, wb := wsID("sc-ids-a"), wsID("sc-ids-b")
	r := newRig(t, wa, wb)
	r.seedScopes(t, wa)
	r.seedScopes(t, wb)
	r.owner(t, wa, `INSERT INTO customers (id, workspace_id, name, slug, deleted_at) VALUES ('`+sid(wa, "gone").String()+`', ':WS:', 'G', 'g', now());
INSERT INTO customers (id, workspace_id, name, slug, merged_into_customer_id) VALUES ('`+sid(wa, "merged").String()+`', ':WS:', 'M', 'm', '`+sid(wa, "c1").String()+`');
INSERT INTO customer_tiers (id, workspace_id, key, name, sort_key, archived_at) VALUES ('`+sid(wa, "arch").String()+`', ':WS:', 'old', 'Old', 'z', now())`)
	c := r.scopedCat(t, wa, "Cat A", nil)
	bad := map[string]scopes.Ref{
		"unknown":   {Type: kb.ScopeCustomer, ID: uuid.New()},
		"other ws":  cust(wb, "1"),
		"tier ws":   tier(wb, "1"),
		"deleted":   {Type: kb.ScopeCustomer, ID: sid(wa, "gone")},
		"merged":    {Type: kb.ScopeCustomer, ID: sid(wa, "merged")},
		"archived":  {Type: kb.ScopeTier, ID: sid(wa, "arch")},
		"wrongtype": {Type: kb.ScopeCustomer, ID: sid(wa, "t1")},
	}
	want := ""
	for name, b := range bad {
		_, err := r.setScopes(wa, c, cust(wa, "1"), b)
		if code(err) != kb.CodeScopeUnknown {
			t.Fatalf("%s: %v", name, err)
		}
		if got := body(t, err); want == "" {
			want = got
		} else if got != want {
			t.Fatalf("%s answers differently:\n%s\n%s", name, got, want)
		}
	}
	if r.rows(t, wa, c.ID) != 0 || r.version(t, wa, c.ID) != c.Version {
		t.Fatal("a refused list writes nothing")
	}
	if _, err := r.setScopes(wa, c, make([]scopes.Ref, 101)...); code(err) != "too_many" {
		t.Fatalf("101: %v", err)
	}
}

func TestSetScopesKeepsAnArchivedTierAlreadyStoredAndHidesDeadLabels(t *testing.T) {
	ws := wsID("sc-arch")
	r := newRig(t, ws)
	r.seedScopes(t, ws)
	c := r.mustScopes(t, ws, r.scopedCat(t, ws, "Cat A", nil), tier(ws, "1"), cust(ws, "1"))
	r.owner(t, ws, `UPDATE customer_tiers SET archived_at = now() WHERE id = '`+sid(ws, "t1").String()+`';
UPDATE customers SET merged_into_customer_id = '`+sid(ws, "c2").String()+`' WHERE id = '`+sid(ws, "c1").String()+`'`)
	out, err := r.setScopes(ws, c.Category, tier(ws, "1"), cust(ws, "1"), cust(ws, "3"))
	if err != nil || r.rows(t, ws, c.ID) != 3 {
		t.Fatalf("saving a list that still holds an archived tier and a merged customer: %v", err)
	}
	for _, v := range out.Scopes {
		switch v.ScopeID {
		case sid(ws, "c1"):
			if v.Label != "" {
				t.Fatalf("a merged customer shows no name: %+v", v)
			}
		case sid(ws, "t1"), sid(ws, "c3"):
			if v.Label == "" {
				t.Fatalf("label lost: %+v", v)
			}
		}
	}
}

func TestSetScopesOtherWorkspaceCategoryIs404(t *testing.T) {
	wa, wb := wsID("sc-x-a"), wsID("sc-x-b")
	r := newRig(t, wa, wb)
	r.seedScopes(t, wb)
	c := r.scopedCat(t, wb, "Cat B", nil)
	if _, err := r.setScopes(wa, c); code(err) != "not_found" {
		t.Fatalf("%v", err)
	}
}
