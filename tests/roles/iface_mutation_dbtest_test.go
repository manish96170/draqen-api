//go:build dbtest

package roles

import (
	"context"
	"strings"
	"testing"
)

type mutation struct{ brk, fix, want string }

// bodyMutation rewrites the reviewed definition of sig (pg_get_functiondef) with old replaced by new; the fix restores the reviewed definition.
func bodyMutation(t *testing.T, e *env, sig, old, repl, want string) mutation {
	t.Helper()
	var def string
	if err := e.conn(t, "postgres", "draqen").QueryRow(context.Background(), `SELECT pg_get_functiondef(to_regprocedure($1))`, sig).Scan(&def); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(def, old) {
		t.Fatalf("%s: %q not in the definition", sig, old)
	}
	return mutation{strings.Replace(def, old, repl, 1), def, want}
}

// Each rule of the interface catalogue can fail: drop or widen a policy, widen a grant, grant PUBLIC EXECUTE, drop the pinned search_path, change the owner,
// grant EXECUTE to another role, remove the workspace predicate from a body.
func TestInterfaceMutationsAreCaught(t *testing.T) {
	e := setup(t)
	su := e.conn(t, "postgres", "draqen")
	lim, rd, cl := interfaceFns[0].sig, interfaceFns[2].sig, interfaceFns[3].sig
	tenant := "CREATE POLICY definer_tenant_envelope ON outbox FOR SELECT TO draqen_definer USING " + tenantPredicate
	ms := []mutation{
		{"DROP POLICY limiter_definer ON rate_limit_buckets", "CREATE POLICY limiter_definer ON rate_limit_buckets FOR ALL TO draqen_definer USING (true) WITH CHECK (true)", "limiter_definer policy missing"},
		{"ALTER POLICY limiter_definer ON rate_limit_buckets USING (workspace_id IS NULL)", "ALTER POLICY limiter_definer ON rate_limit_buckets USING (true)", "policy expression differs: limiter_definer"},
		{"CREATE POLICY open ON rate_limit_buckets TO draqen_system USING (true)", "DROP POLICY open ON rate_limit_buckets", "policy of rate_limit_buckets names the system role"},
		{"GRANT SELECT ON rate_limit_buckets TO draqen_system", "REVOKE SELECT ON rate_limit_buckets FROM draqen_system", "system role has a privilege on rate_limit_buckets"},
		{"GRANT UPDATE (level) ON rate_limit_buckets TO draqen_system", "REVOKE UPDATE (level) ON rate_limit_buckets FROM draqen_system", "system role has a privilege on rate_limit_buckets"},
		{"GRANT EXECUTE ON FUNCTION " + lim + " TO PUBLIC", "REVOKE EXECUTE ON FUNCTION " + lim + " FROM PUBLIC", "PUBLIC can execute: ops.limiter_merge_bucket"},
		{"GRANT EXECUTE ON FUNCTION " + rd + " TO PUBLIC", "REVOKE EXECUTE ON FUNCTION " + rd + " FROM PUBLIC", "PUBLIC can execute: ops.read_outbox_envelope"},
		{"GRANT EXECUTE ON FUNCTION " + lim + " TO draqen_app", "REVOKE EXECUTE ON FUNCTION " + lim + " FROM draqen_app", "unexpected EXECUTE for draqen_app: ops.limiter_merge_bucket"},
		{"GRANT EXECUTE ON FUNCTION " + cl + " TO draqen_system", "REVOKE EXECUTE ON FUNCTION " + cl + " FROM draqen_system", "unexpected EXECUTE for draqen_system: ops.claim_consumer_inbox"},
		{"GRANT EXECUTE ON FUNCTION " + rd + " TO draqen_worker", "REVOKE EXECUTE ON FUNCTION " + rd + " FROM draqen_worker", "unexpected EXECUTE for draqen_worker: ops.read_outbox_envelope"},
		{"ALTER FUNCTION " + lim + " RESET search_path", "ALTER FUNCTION " + lim + " SET search_path = pg_catalog, pg_temp", "search_path not pinned: ops.limiter_merge_bucket"},
		{"ALTER FUNCTION " + cl + " SET search_path = public", "ALTER FUNCTION " + cl + " SET search_path = pg_catalog, pg_temp", "search_path not pinned: ops.claim_consumer_inbox"},
		{"ALTER FUNCTION " + rd + " OWNER TO draqen_migrate", "ALTER FUNCTION " + rd + " OWNER TO draqen_definer", "not a definer function of draqen_definer: ops.read_outbox_envelope"},
		{"GRANT SELECT (id) ON outbox TO draqen_app", "REVOKE SELECT (id) ON outbox FROM draqen_app", "app role has a privilege on outbox beyond INSERT"},
		{"GRANT UPDATE (relayed_at) ON outbox TO draqen_app", "REVOKE UPDATE (relayed_at) ON outbox FROM draqen_app", "app role has a privilege on outbox beyond INSERT"},
		{"GRANT SELECT, INSERT ON consumer_inbox TO draqen_app", "REVOKE SELECT, INSERT ON consumer_inbox FROM draqen_app", "app role has a privilege on consumer_inbox"},
		{"DROP POLICY definer_tenant_envelope ON outbox", tenant, "definer_tenant_envelope policy missing"},
		{"ALTER POLICY definer_tenant_envelope ON outbox USING (true)", "ALTER POLICY definer_tenant_envelope ON outbox USING " + tenantPredicate, "policy expression differs: definer_tenant_envelope"},
		{"GRANT UPDATE (workspace_id) ON outbox TO draqen_system", "REVOKE UPDATE (workspace_id) ON outbox FROM draqen_system", "system role may insert a tenant outbox row or move a row"},
		bodyMutation(t, e, rd, "AND o.workspace_id = v_ws", "", "body differs from the reviewed one: ops.read_outbox_envelope"),
		bodyMutation(t, e, cl, "WHERE NOT EXISTS (", "WHERE true OR NOT EXISTS (", "body differs from the reviewed one: ops.claim_consumer_inbox"),
		bodyMutation(t, e, lim, "IF v_owner IS DISTINCT FROM v_ws THEN", "IF false THEN", "body differs from the reviewed one: ops.limiter_merge_bucket"),
		bodyMutation(t, e, cl, "i.workspace_id = v_ws AND ", "", "body differs from the reviewed one: ops.claim_consumer_inbox"),
		bodyMutation(t, e, interfaceFns[1].sig, "AND b.workspace_id IS NOT DISTINCT FROM v_ws", "", "body differs from the reviewed one: ops.limiter_read_bucket"),
	}
	for _, m := range ms {
		if _, err := su.Exec(context.Background(), m.brk); err != nil {
			t.Fatalf("%s: %v", m.brk, err)
		}
		v := strings.Join(interfaceViolations(t, e), "\n")
		if _, err := su.Exec(context.Background(), m.fix); err != nil {
			t.Fatalf("%s: %v", m.fix, err)
		}
		if !strings.Contains(v, m.want) {
			t.Errorf("%.80s: want %q, got:\n%s", m.brk, m.want, v)
		}
	}
	if v := interfaceViolations(t, e); len(v) > 0 {
		t.Fatalf("not restored: %v", v)
	}
}
