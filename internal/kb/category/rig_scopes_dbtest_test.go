//go:build dbtest

package category_test

import (
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/kb"
	"github.com/manish96170/draqen-api/internal/kb/category"
	"github.com/manish96170/draqen-api/internal/kb/scopes"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

func sid(ws uuid.UUID, tag string) uuid.UUID { return uuid.NewSHA1(ws, []byte("kb09c/"+tag)) }

func cust(ws uuid.UUID, n string) scopes.Ref {
	return scopes.Ref{Type: kb.ScopeCustomer, ID: sid(ws, "c"+n)}
}

func tier(ws uuid.UUID, n string) scopes.Ref {
	return scopes.Ref{Type: kb.ScopeTier, ID: sid(ws, "t"+n)}
}

// seedScopes adds customers c1 (tier t1), c2 (no tier), c3 (tier t2) and the tiers t1, t2 with ids derived from the workspace.
func (r *rig) seedScopes(t *testing.T, ws uuid.UUID) {
	t.Helper()
	sql := `INSERT INTO customer_tiers (id, workspace_id, key, name, sort_key) VALUES (':t1:', ':WS:', 't1', 'T1', 'a'), (':t2:', ':WS:', 't2', 'T2', 'b');
INSERT INTO customers (id, workspace_id, name, slug, tier_id) VALUES (':c1:', ':WS:', 'c1', 'c1', ':t1:'), (':c2:', ':WS:', 'c2', 'c2', NULL), (':c3:', ':WS:', 'c3', 'c3', ':t2:');`
	for _, n := range []string{"c1", "c2", "c3", "t1", "t2"} {
		sql = strings.ReplaceAll(sql, ":"+n+":", sid(ws, n).String())
	}
	r.owner(t, ws, sql)
}

func (r *rig) owner(t *testing.T, ws uuid.UUID, sql string) {
	t.Helper()
	r.tdb.OwnerExec(t, "SELECT set_config('app.workspace_id', '"+ws.String()+"', false);\n"+strings.ReplaceAll(sql, ":WS:", ws.String()))
}

func (r *rig) setScopes(ws uuid.UUID, c kb.Category, refs ...scopes.Ref) (category.Scoped, error) {
	return r.svc.SetScopes(r.ctx, actor(ws), category.ScopesInput{ID: c.ID, ExpectedVersion: c.Version, Scopes: refs})
}

func (r *rig) mustScopes(t *testing.T, ws uuid.UUID, c kb.Category, refs ...scopes.Ref) category.Scoped {
	t.Helper()
	out, err := r.setScopes(ws, c, refs...)
	if err != nil {
		t.Fatalf("set scopes: %v", err)
	}
	return out
}

func (r *rig) rows(t *testing.T, ws, id uuid.UUID) int {
	t.Helper()
	return r.count(t, ws, `SELECT count(*) FROM kb_audience_scopes WHERE target_id = $1`, id)
}

func (r *rig) version(t *testing.T, ws, id uuid.UUID) int {
	t.Helper()
	return r.count(t, ws, `SELECT version FROM kb_categories WHERE id = $1`, id)
}

func (r *rig) scopedCat(t *testing.T, ws uuid.UUID, name string, parent *uuid.UUID) kb.Category {
	t.Helper()
	return r.createAs(t, ws, name, kb.AudienceCustomers, parent)
}

func customerActor(ws uuid.UUID, n string) reqctx.Actor {
	a := actor(ws)
	a.MemberType, a.CustomerID = "customer", sid(ws, "c"+n)
	return a
}

func refs(r ...scopes.Ref) []scopes.Ref { return r }

// ownerInt runs sql as the schema owner with the workspace GUC set and scans one int.
func (r *rig) ownerInt(t *testing.T, ws uuid.UUID, sql string, args ...any) (n int) {
	t.Helper()
	cn := r.tdb.OwnerConn(t)
	if _, err := cn.Exec(bg, `SELECT set_config('app.workspace_id', $1, false)`, ws.String()); err != nil {
		t.Fatal(err)
	}
	if err := cn.QueryRow(bg, sql, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}
