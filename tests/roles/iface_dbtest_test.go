//go:build dbtest

package roles

import (
	"context"
	"strings"
	"testing"
)

// The definer interfaces of the limiter (D3) and of the relay and consumers (D4), from migration 20260101000520: one function per operation, each
// executable by exactly one runtime role. interfaceViolations proves it from the catalogue; the mutation test shows every rule can fail.
type ifn struct{ sig, grantee string }

var interfaceFns = []ifn{
	{"ops.limiter_merge_bucket(uuid, text, text, text, double precision, double precision, double precision)", "draqen_system"},
	{"ops.limiter_read_bucket(uuid, text, text, text)", "draqen_system"},
	{"ops.read_outbox_envelope(uuid, timestamptz)", "draqen_app"},
	{"ops.claim_consumer_inbox(text, uuid)", "draqen_app"},
}

func interfaceViolations(t testing.TB, e *env) []string {
	t.Helper()
	var v []string
	ctx := context.Background()
	su := e.conn(t, "postgres", "draqen")
	for _, f := range interfaceFns {
		var secdef bool
		var owner string
		var cfg []string
		var public bool
		var who []string
		err := su.QueryRow(ctx, `SELECT p.prosecdef, p.proowner::regrole::text, coalesce(p.proconfig, '{}'),
		  p.proacl IS NULL OR EXISTS (SELECT 1 FROM aclexplode(p.proacl) x WHERE x.grantee = 0),
		  coalesce((SELECT array_agg(r.rolname ORDER BY r.rolname) FROM pg_roles r WHERE r.rolname LIKE 'draqen\_%' AND has_function_privilege(r.oid, p.oid, 'EXECUTE')), '{}')
		  FROM pg_proc p WHERE p.oid = to_regprocedure($1)`, f.sig).Scan(&secdef, &owner, &cfg, &public, &who)
		if err != nil {
			v = append(v, "missing function: "+f.sig)
			continue
		}
		if !secdef || owner != "draqen_definer" {
			v = append(v, "not a definer function of draqen_definer: "+f.sig)
		}
		if len(cfg) != 1 || cfg[0] != "search_path=pg_catalog, pg_temp" {
			v = append(v, "search_path not pinned: "+f.sig)
		}
		if public {
			v = append(v, "PUBLIC can execute: "+f.sig)
		}
		for _, r := range who {
			if r != f.grantee && r != "draqen_definer" {
				v = append(v, "unexpected EXECUTE for "+r+": "+f.sig)
			}
		}
		if !contains(who, f.grantee) {
			v = append(v, "grantee cannot execute: "+f.sig)
		}
	}
	chk := func(msg, sql string) {
		var bad bool
		if err := su.QueryRow(ctx, sql).Scan(&bad); err != nil || bad {
			v = append(v, msg)
		}
	}
	chk("system role has a privilege on rate_limit_buckets", `SELECT has_any_column_privilege('draqen_system', 'public.rate_limit_buckets', 'SELECT,INSERT,UPDATE,REFERENCES') OR has_table_privilege('draqen_system', 'public.rate_limit_buckets', 'DELETE,TRUNCATE')`)
	chk("a policy of rate_limit_buckets names the system role", `SELECT EXISTS (SELECT 1 FROM pg_policies WHERE tablename = 'rate_limit_buckets' AND policyname <> 'system_buckets' AND 'draqen_system' = ANY (roles::text[]))`)
	chk("limiter_definer policy missing", `SELECT NOT EXISTS (SELECT 1 FROM pg_policies WHERE tablename = 'rate_limit_buckets' AND policyname = 'limiter_definer' AND roles = '{draqen_definer}')`)
	chk("app role has a privilege on outbox beyond INSERT", `SELECT has_any_column_privilege('draqen_app', 'public.outbox', 'SELECT,UPDATE,REFERENCES') OR has_table_privilege('draqen_app', 'public.outbox', 'DELETE,TRUNCATE')`)
	chk("app role has a privilege on consumer_inbox", `SELECT has_any_column_privilege('draqen_app', 'public.consumer_inbox', 'SELECT,INSERT,UPDATE,REFERENCES') OR has_table_privilege('draqen_app', 'public.consumer_inbox', 'DELETE,TRUNCATE')`)
	chk("definer_tenant_envelope policy missing", `SELECT NOT EXISTS (SELECT 1 FROM pg_policies WHERE tablename = 'outbox' AND policyname = 'definer_tenant_envelope' AND roles = '{draqen_definer}' AND cmd = 'SELECT')`)
	chk("system role may insert a tenant outbox row or move a row", `SELECT has_column_privilege('draqen_system', 'public.outbox', 'workspace_id', 'UPDATE') OR has_column_privilege('draqen_system', 'public.outbox', 'envelope', 'UPDATE')`)
	return v
}

func contains(l []string, s string) bool {
	for _, x := range l {
		if x == s {
			return true
		}
	}
	return false
}

func TestInterfaceCatalogue(t *testing.T) {
	e := setup(t)
	if v := interfaceViolations(t, e); len(v) > 0 {
		t.Fatalf("interface violations:\n%s", strings.Join(v, "\n"))
	}
}

// Each rule of the interface catalogue can fail: drop a policy, widen a grant, grant PUBLIC EXECUTE, drop the pinned search_path, move the owner.
func TestInterfaceMutationsAreCaught(t *testing.T) {
	e := setup(t)
	su := e.conn(t, "postgres", "draqen")
	lim, rd, cl := interfaceFns[0].sig, interfaceFns[2].sig, interfaceFns[3].sig
	for _, m := range []struct{ brk, fix, want string }{
		{"DROP POLICY limiter_definer ON rate_limit_buckets", "CREATE POLICY limiter_definer ON rate_limit_buckets FOR ALL TO draqen_definer USING (true) WITH CHECK (true)", "limiter_definer policy missing"},
		{"CREATE POLICY open ON rate_limit_buckets TO draqen_system USING (true)", "DROP POLICY open ON rate_limit_buckets", "policy of rate_limit_buckets names the system role"},
		{"GRANT SELECT ON rate_limit_buckets TO draqen_system", "REVOKE SELECT ON rate_limit_buckets FROM draqen_system", "system role has a privilege on rate_limit_buckets"},
		{"GRANT UPDATE (level) ON rate_limit_buckets TO draqen_system", "REVOKE UPDATE (level) ON rate_limit_buckets FROM draqen_system", "system role has a privilege on rate_limit_buckets"},
		{"GRANT EXECUTE ON FUNCTION " + lim + " TO PUBLIC", "REVOKE EXECUTE ON FUNCTION " + lim + " FROM PUBLIC", "PUBLIC can execute: ops.limiter_merge_bucket"},
		{"GRANT EXECUTE ON FUNCTION " + rd + " TO PUBLIC", "REVOKE EXECUTE ON FUNCTION " + rd + " FROM PUBLIC", "PUBLIC can execute: ops.read_outbox_envelope"},
		{"GRANT EXECUTE ON FUNCTION " + lim + " TO draqen_app", "REVOKE EXECUTE ON FUNCTION " + lim + " FROM draqen_app", "unexpected EXECUTE for draqen_app: ops.limiter_merge_bucket"},
		{"GRANT EXECUTE ON FUNCTION " + cl + " TO draqen_system", "REVOKE EXECUTE ON FUNCTION " + cl + " FROM draqen_system", "unexpected EXECUTE for draqen_system: ops.claim_consumer_inbox"},
		{"ALTER FUNCTION " + lim + " RESET search_path", "ALTER FUNCTION " + lim + " SET search_path = pg_catalog, pg_temp", "search_path not pinned: ops.limiter_merge_bucket"},
		{"ALTER FUNCTION " + cl + " SET search_path = public", "ALTER FUNCTION " + cl + " SET search_path = pg_catalog, pg_temp", "search_path not pinned: ops.claim_consumer_inbox"},
		{"ALTER FUNCTION " + rd + " OWNER TO draqen_migrate", "ALTER FUNCTION " + rd + " OWNER TO draqen_definer", "not a definer function of draqen_definer: ops.read_outbox_envelope"},
		{"GRANT SELECT (id) ON outbox TO draqen_app", "REVOKE SELECT (id) ON outbox FROM draqen_app", "app role has a privilege on outbox beyond INSERT"},
		{"GRANT UPDATE (relayed_at) ON outbox TO draqen_app", "REVOKE UPDATE (relayed_at) ON outbox FROM draqen_app", "app role has a privilege on outbox beyond INSERT"},
		{"GRANT SELECT, INSERT ON consumer_inbox TO draqen_app", "REVOKE SELECT, INSERT ON consumer_inbox FROM draqen_app", "app role has a privilege on consumer_inbox"},
		{"DROP POLICY definer_tenant_envelope ON outbox", "CREATE POLICY definer_tenant_envelope ON outbox FOR SELECT TO draqen_definer USING (true)", "definer_tenant_envelope policy missing"},
		{"GRANT UPDATE (workspace_id) ON outbox TO draqen_system", "REVOKE UPDATE (workspace_id) ON outbox FROM draqen_system", "system role may insert a tenant outbox row or move a row"},
	} {
		if _, err := su.Exec(context.Background(), m.brk); err != nil {
			t.Fatalf("%s: %v", m.brk, err)
		}
		v := strings.Join(interfaceViolations(t, e), "\n")
		if _, err := su.Exec(context.Background(), m.fix); err != nil {
			t.Fatalf("%s: %v", m.fix, err)
		}
		if !strings.Contains(v, m.want) {
			t.Errorf("%s: want %q, got:\n%s", m.brk, m.want, v)
		}
	}
	if v := interfaceViolations(t, e); len(v) > 0 {
		t.Fatalf("not restored: %v", v)
	}
}
