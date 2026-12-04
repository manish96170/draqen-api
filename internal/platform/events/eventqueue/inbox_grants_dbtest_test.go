//go:build dbtest

package eventqueue_test

import (
	"context"
	"reflect"
	"sort"
	"testing"
)

// The role graph of ops.claim_consumer_inbox after the 48 hour redefinition (U85): one definer-owned SECURITY DEFINER function with a fixed
// search_path, EXECUTE for draqen_app only (no PUBLIC, no grant option), and no direct access of draqen_app to the table.
func TestInboxFunctionRoleGraph(t *testing.T) {
	e, ctx := startPG(t), context.Background()
	const fn = "'ops.claim_consumer_inbox(text, uuid)'::regprocedure"
	var owner string
	var secdef bool
	var cfg []string
	if err := e.admin.QueryRow(ctx, "SELECT pg_get_userbyid(proowner), prosecdef, coalesce(proconfig, '{}') FROM pg_proc WHERE oid = "+fn).Scan(&owner, &secdef, &cfg); err != nil {
		t.Fatal(err)
	}
	if owner != "draqen_definer" || !secdef || !reflect.DeepEqual(cfg, []string{"search_path=pg_catalog, pg_temp"}) {
		t.Errorf("owner=%s secdef=%v config=%v", owner, secdef, cfg)
	}
	rows, err := e.admin.Query(ctx, "SELECT CASE a.grantee WHEN 0 THEN 'PUBLIC' ELSE pg_get_userbyid(a.grantee) END, a.privilege_type, a.is_grantable FROM pg_proc p, aclexplode(p.proacl) a WHERE p.oid = "+fn)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for rows.Next() {
		var g, p string
		var grantable bool
		if err := rows.Scan(&g, &p, &grantable); err != nil {
			t.Fatal(err)
		}
		if grantable {
			p += " WITH GRANT OPTION"
		}
		got = append(got, g+" "+p)
	}
	rows.Close()
	sort.Strings(got)
	if want := []string{"draqen_app EXECUTE", "draqen_definer EXECUTE"}; !reflect.DeepEqual(got, want) {
		t.Errorf("function ACL %v, want %v", got, want)
	}
	for _, p := range []string{"SELECT", "INSERT", "UPDATE", "DELETE"} {
		if scalar[bool](t, e.admin, "SELECT has_table_privilege('draqen_app', 'public.consumer_inbox', $1)", p) {
			t.Errorf("draqen_app holds %s on consumer_inbox", p)
		}
	}
	if scalar[bool](t, e.admin, "SELECT has_schema_privilege('draqen_definer', 'ops', 'CREATE')") {
		t.Error("CREATE on schema ops stayed with draqen_definer after the window")
	}
}
