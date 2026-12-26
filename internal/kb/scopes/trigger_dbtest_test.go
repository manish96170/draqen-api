//go:build dbtest

package scopes_test

import (
	"context"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

func TestTriggerAcceptsReferencesOfTheSameWorkspace(t *testing.T) {
	w := newWorld(t, "ok")
	for _, c := range []struct{ tt, target, st, scope string }{
		{"article", "art", "customer", "cust"}, {"article", "art", "tier", "tier"}, {"category", "cat", "customer", "cust"}, {"category", "cat", "tier", "tier"},
	} {
		if err := w.insert(t, w.a, c.tt, w.id(w.a, c.target), c.st, w.id(w.a, c.scope)); err != nil {
			t.Fatalf("%v: %v", c, err)
		}
	}
}

func TestTriggerRefusesAScopeOfAnotherWorkspaceOrNowhere(t *testing.T) {
	w := newWorld(t, "scope")
	art := w.id(w.a, "art")
	for name, c := range map[string]struct {
		st    string
		scope uuid.UUID
	}{
		"customer of another workspace": {"customer", w.id(w.b, "cust")},
		"tier of another workspace":     {"tier", w.id(w.b, "tier")},
		"unknown customer":              {"customer", uid("nobody")},
		"unknown tier":                  {"tier", uid("nobody")},
		"tier id as customer":           {"customer", w.id(w.a, "tier")},
		"customer id as tier":           {"tier", w.id(w.a, "cust")},
	} {
		t.Run(name, func(t *testing.T) { refusedRef(t, w.insert(t, w.a, "article", art, c.st, c.scope), "scope") })
	}
	if n := w.count(t, w.a, art); n != 0 {
		t.Fatalf("%d rows stored", n)
	}
}

func TestTriggerRefusesATargetOfAnotherWorkspaceOrOfAnotherType(t *testing.T) {
	w := newWorld(t, "target")
	cust := w.id(w.a, "cust")
	refusedRef(t, w.insert(t, w.a, "article", w.id(w.b, "art"), "customer", cust), "target")
	refusedRef(t, w.insert(t, w.a, "category", w.id(w.b, "cat"), "customer", cust), "target")
	refusedRef(t, w.insert(t, w.a, "article", uid("nobody"), "customer", cust), "target")
	refusedRef(t, w.insert(t, w.a, "article", w.id(w.a, "cat"), "customer", cust), "target")
	refusedRef(t, w.insert(t, w.a, "category", w.id(w.a, "art"), "customer", cust), "target")
}

func TestTriggerAcceptsADeletedMergedOrArchivedReference(t *testing.T) {
	w := newWorld(t, "live")
	art := w.id(w.a, "art")
	for _, c := range [][2]string{{"customer", "gone"}, {"customer", "merged"}, {"tier", "arch"}} {
		if err := w.insert(t, w.a, "article", art, c[0], w.id(w.a, c[1])); err != nil {
			t.Fatalf("%v: the trigger checks existence only: %v", c, err)
		}
	}
}

func TestTriggerGuardsTheUpdatePath(t *testing.T) {
	w := newWorld(t, "upd")
	art, ws := w.id(w.a, "art"), w.a
	if err := w.insert(t, ws, "article", art, "customer", w.id(ws, "cust")); err != nil {
		t.Fatal(err)
	}
	upd := func(set string, arg any) error {
		return w.app(t, ws, func(ctx context.Context, q db.Querier) error {
			_, err := q.Exec(ctx, `UPDATE kb_audience_scopes SET `+set+` WHERE target_id = $2`, arg, art)
			return err
		})
	}
	refusedRef(t, upd("scope_id = $1", w.id(w.b, "cust")), "scope")
	refusedRef(t, upd("scope_id = $1", uid("nobody")), "scope")
	refusedRef(t, upd("target_id = $1", w.id(w.b, "art")), "target")
	if err := upd("scope_id = $1", w.id(ws, "merged")); err != nil {
		t.Fatalf("a merge rewrite to a row of the workspace: %v", err)
	}
	if err := upd("scope_type = 'tier', scope_id = $1", w.id(ws, "tier")); err != nil {
		t.Fatal(err)
	}
	refusedRef(t, upd("scope_type = 'customer', scope_id = $1", w.id(ws, "tier")), "scope")
}

func TestTriggerRepairsNothingAndLeavesOtherUpdatesAlone(t *testing.T) {
	w := newWorld(t, "legacy")
	art := w.id(w.a, "art")
	w.tdb.OwnerExec(t, `SELECT set_config('app.workspace_id', '`+w.a.String()+`', false); ALTER TABLE kb_audience_scopes DISABLE TRIGGER guard_scope_refs;
INSERT INTO kb_audience_scopes (id, workspace_id, target_type, target_id, scope_type, scope_id) VALUES (gen_random_uuid(), '`+w.a.String()+`', 'article', '`+art.String()+`', 'customer', '`+uid("dangling").String()+`');
ALTER TABLE kb_audience_scopes ENABLE TRIGGER guard_scope_refs;`)
	if n := w.count(t, w.a, art); n != 1 {
		t.Fatalf("the row of before the trigger is gone: %d", n)
	}
	err := w.app(t, w.a, func(ctx context.Context, q db.Querier) error {
		_, err := q.Exec(ctx, `UPDATE kb_audience_scopes SET updated_at = now() WHERE target_id = $1`, art)
		return err
	})
	if err != nil {
		t.Fatalf("an update of an unrelated column must not fire the guard: %v", err)
	}
	if err := w.app(t, w.a, func(ctx context.Context, q db.Querier) error {
		_, err := q.Exec(ctx, `DELETE FROM kb_audience_scopes WHERE target_id = $1`, art)
		return err
	}); err != nil {
		t.Fatal(err)
	}
}

func TestTriggerRunsAsTheInvokerNotAsAnOwner(t *testing.T) {
	w := newWorld(t, "invoker")
	var definer bool
	err := w.app(t, w.a, func(ctx context.Context, q db.Querier) error {
		return q.QueryRow(ctx, `SELECT prosecdef FROM pg_proc WHERE proname = 'kb_guard_scope_refs'`).Scan(&definer)
	})
	if err != nil || definer {
		t.Fatalf("security definer=%v err=%v", definer, err)
	}
	// the app role of workspace B cannot see a row of A, so the same insert fails there too
	refusedRef(t, w.insert(t, w.b, "article", w.id(w.a, "art"), "customer", w.id(w.b, "cust")), "target")
}

// With row-level security off for the owner, the explicit workspace predicate of the trigger alone refuses a cross-tenant id and a tenant move.
func TestTriggerWorkspacePredicateHoldsWithoutRowSecurity(t *testing.T) {
	w := newWorld(t, "owner")
	a, b := w.a.String(), w.b.String()
	cn := w.tdb.OwnerConn(t) // closed after the cleanups below, which run first
	for _, tb := range []string{"kb_audience_scopes", "kb_articles", "kb_categories", "customers", "customer_tiers"} {
		if _, err := cn.Exec(bg, `ALTER TABLE `+tb+` NO FORCE ROW LEVEL SECURITY`); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _, _ = cn.Exec(bg, `ALTER TABLE `+tb+` FORCE ROW LEVEL SECURITY`) })
	}
	ins := `INSERT INTO kb_audience_scopes (id, workspace_id, target_type, target_id, scope_type, scope_id) VALUES (gen_random_uuid(), $1, 'article', $2, $3, $4)`
	_, err := cn.Exec(bg, ins, a, w.id(w.a, "art"), "customer", w.id(w.b, "cust"))
	refusedRef(t, err, "scope")
	_, err = cn.Exec(bg, ins, a, w.id(w.b, "art"), "customer", w.id(w.a, "cust"))
	refusedRef(t, err, "target")
	if _, err = cn.Exec(bg, ins, a, w.id(w.a, "art"), "customer", w.id(w.a, "cust")); err != nil {
		t.Fatal(err)
	}
	_, err = cn.Exec(bg, `UPDATE kb_audience_scopes SET workspace_id = $1 WHERE workspace_id = $2`, b, a)
	refusedRef(t, err, "target")
}
