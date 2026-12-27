//go:build dbtest

package article_test

import (
	"encoding/json"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/kb/scopes"
	"github.com/manish96170/draqen-api/internal/platform/apperr"
)

func problemOf(t *testing.T, err error) string {
	t.Helper()
	ae, ok := err.(*apperr.Error)
	if !ok {
		t.Fatalf("not a problem: %v", err)
	}
	b, _ := json.Marshal(ae)
	return string(b)
}

// An id that is unknown, of another workspace, deleted, merged away or an archived tier all answer ONE 422, byte for byte, naming the index.
func TestSetScopesAnswersOneGenericProblemForEveryUnusableId(t *testing.T) {
	wa, wb := uid("sc-ids-a"), uid("sc-ids-b")
	r := newRig(t, wa, wb)
	r.owner(t, wa, `INSERT INTO customers (id, workspace_id, name, slug, deleted_at) VALUES ('`+uid("gone").String()+`', ':WS:', 'G', 'g', now());
INSERT INTO customers (id, workspace_id, name, slug) VALUES ('`+uid("target").String()+`', ':WS:', 'T', 't');
INSERT INTO customers (id, workspace_id, name, slug, merged_into_customer_id) VALUES ('`+uid("merged").String()+`', ':WS:', 'M', 'm', '`+uid("target").String()+`');
INSERT INTO customer_tiers (id, workspace_id, key, name, sort_key, archived_at) VALUES ('`+uid("arch").String()+`', ':WS:', 'old', 'Old', 'z', now())`)
	a := r.scoped(t, wa, "A")
	bad := map[string]scopes.Ref{
		"unknown":  {Type: cust(wa, "1").Type, ID: uuid.New()},
		"other-ws": cust(wb, "1"),
		"deleted":  {Type: cust(wa, "1").Type, ID: uid("gone")},
		"merged":   {Type: cust(wa, "1").Type, ID: uid("merged")},
		"archived": {Type: tier(wa, "1").Type, ID: uid("arch")},
		"tier-ws":  tier(wb, "1"),
	}
	var want string
	for name, ref := range bad {
		_, err := r.setScopes(wa, a, cust(wa, "1"), ref)
		got := problemOf(t, err)
		if want == "" {
			want = got
		}
		if got != want || code(err) != "kb.scope_unknown" {
			t.Fatalf("%s: %s\nwant %s", name, got, want)
		}
	}
	if r.rows(t, wa, a.ID) != 0 {
		t.Fatal("a refused list left rows")
	}
}

func TestSetScopesKeepsAnArchivedTierThatIsAlreadyStored(t *testing.T) {
	ws := uid("sc-arch")
	r := newRig(t, ws)
	a := r.mustScopes(t, ws, r.scoped(t, ws, "A"), tier(ws, "1"), cust(ws, "1"))
	r.owner(t, ws, `UPDATE customer_tiers SET archived_at = now() WHERE id = '`+tier(ws, "1").ID.String()+`'`)
	b, err := r.setScopes(ws, a, tier(ws, "1"), cust(ws, "2"))
	if err != nil || r.rows(t, ws, a.ID) != 2 || b.Version != a.Version+1 {
		t.Fatalf("an unchanged archived tier may stay: %v", err)
	}
	c, err := r.setScopes(ws, b, tier(ws, "1"), tier(ws, "2"), cust(ws, "2"))
	if err != nil {
		t.Fatal(err)
	}
	r.owner(t, ws, `UPDATE customer_tiers SET archived_at = now() WHERE id = '`+tier(ws, "2").ID.String()+`'`)
	r.owner(t, ws, `INSERT INTO customer_tiers (id, workspace_id, key, name, sort_key, archived_at) VALUES ('`+tier(ws, "3").ID.String()+`', ':WS:', 't3', 'T3', 'c', now())`)
	if _, err = r.setScopes(ws, c, tier(ws, "3")); code(err) != "kb.scope_unknown" {
		t.Fatalf("a new archived tier is refused: %v", err)
	}
}

func TestSetScopesShapeErrorsNameOnlyTheEntry(t *testing.T) {
	ws := uid("sc-shape")
	r := newRig(t, ws)
	a := r.scoped(t, ws, "A")
	over := make([]scopes.Ref, 101)
	for i := range over {
		over[i] = scopes.Ref{Type: cust(ws, "1").Type, ID: uuid.New()}
	}
	if _, err := r.setScopes(ws, a, over...); code(err) != "too_many" {
		t.Fatalf("%v", err)
	}
	if _, err := r.setScopes(ws, a, scopes.Ref{Type: "group", ID: uuid.New()}); code(err) != "invalid" {
		t.Fatalf("%v", err)
	}
}
