//go:build dbtest

package roles

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"testing"
)

var runtimeRoles = []string{"draqen_app", "draqen_worker", "draqen_system", "draqen_authn", "draqen_public", "draqen_reporting", "draqen_rollup", "draqen_instance"}
var modeRoles = []string{"draqen_bulk_import", "draqen_security_assign", "draqen_security_override", "draqen_support_access"}

// the definer inventory of data-model/01 3.0.3 as far as it exists in the platform module
var definerInventory = []string{"sla.claim_due_sla", "desk.claim_due_csat", "desk.resolve_csat_token", "email.resolve_inbound_address", "email.resolve_email_provider_message", "planning.claim_due_view_subscriptions", "planning.claim_due_schedules", "planning.claim_idle_rooms", "planning.claim_due_kb_publications", "doc.purge_expired_collab_tickets", "app.set_context", "audit.write", "ops.next_sync_id", "ops.system_job_payload", "ops.claim_job_by_id", "ops.system_outbox_envelope",
	"ops.limiter_merge_bucket", "ops.limiter_read_bucket", "ops.read_outbox_envelope", "ops.claim_consumer_inbox", "ops.limiter_merge", "ops.partition_default_guard", "ops.raise_partition_default_used", "config.resolve_custom_domain", "config.branding_public", "config.list_blueprints", "issues.reassign_user", "billing.seat_ledger_begin", "billing.seat_ledger_append", "billing.seat_ledger_by_key", "billing.seat_ledger_head", "billing.seat_peak_between", "billing.seat_snapshot_put", "billing.seat_snapshots_between", "billing.seat_trueup_settle", "customers.issue_counts"}

func column(t testing.TB, e *env, sql string, args ...any) []string {
	t.Helper()
	rows, err := e.conn(t, "postgres", "draqen").Query(context.Background(), sql, args...)
	if err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			t.Fatal(err)
		}
		out = append(out, s)
	}
	if rows.Err() != nil {
		t.Fatal(rows.Err())
	}
	sort.Strings(out)
	return out
}

// violations reads the catalogue and returns every deviation from DEC-1 that the migration and the roles script must keep; empty means clean.
func violations(t testing.TB, e *env) []string {
	t.Helper()
	var v []string
	add := func(prefix string, l []string) {
		for _, s := range l {
			v = append(v, prefix+s)
		}
	}
	add("privileged attribute: ", column(t, e, `SELECT rolname FROM pg_roles WHERE rolname LIKE 'draqen\_%' AND rolname <> 'draqen_migrate' AND (rolsuper OR rolbypassrls OR rolcreaterole OR rolcreatedb OR rolreplication)`))
	add("mode role can log in: ", column(t, e, `SELECT rolname FROM pg_roles WHERE rolname = ANY($1) AND rolcanlogin`, append([]string{"draqen_definer"}, modeRoles...)))
	add("must be NOINHERIT: ", column(t, e, `SELECT rolname FROM pg_roles WHERE rolname IN ('draqen_worker', 'draqen_system') AND rolinherit`))
	add("unexpected membership: ", column(t, e, `SELECT g.rolname || '>' || u.rolname || ' set=' || m.set_option || ' inherit=' || m.inherit_option || ' admin=' || m.admin_option
	  FROM pg_auth_members m JOIN pg_roles g ON g.oid = m.roleid JOIN pg_roles u ON u.oid = m.member
	  WHERE (g.rolname LIKE 'draqen\_%' OR u.rolname LIKE 'draqen\_%') AND u.rolname <> 'draqen_migrate'
	    AND NOT (m.set_option AND NOT m.inherit_option AND NOT m.admin_option AND (g.rolname, u.rolname) IN (('draqen_app', 'draqen_worker'),
	      ('draqen_bulk_import', 'draqen_worker'), ('draqen_security_override', 'draqen_worker'), ('draqen_support_access', 'draqen_worker'),
	      ('draqen_security_assign', 'draqen_app')))`))
	add("tenant table without FORCE RLS: ", column(t, e, `SELECT c.relname FROM pg_class c JOIN pg_attribute a ON a.attrelid = c.oid AND a.attname = 'workspace_id' AND NOT a.attisdropped
	  WHERE c.relkind IN ('r', 'p') AND c.relnamespace = 'public'::regnamespace AND NOT (c.relrowsecurity AND c.relforcerowsecurity)`))
	add("definer function not locked down: ", column(t, e, `SELECT n.nspname || '.' || p.proname FROM pg_proc p JOIN pg_namespace n ON n.oid = p.pronamespace
	  WHERE p.prosecdef AND n.nspname NOT IN ('pg_catalog', 'information_schema') AND (
	    NOT EXISTS (SELECT 1 FROM unnest(coalesce(p.proconfig, '{}')) c WHERE c LIKE 'search_path=%')
	    OR p.proowner <> 'draqen_definer'::regrole OR p.proacl IS NULL
	    OR EXISTS (SELECT 1 FROM aclexplode(p.proacl) x WHERE x.grantee = 0))`))
	add("definer function outside the inventory: ", column(t, e, `SELECT n.nspname || '.' || p.proname FROM pg_proc p JOIN pg_namespace n ON n.oid = p.pronamespace
	  WHERE p.prosecdef AND n.nspname NOT IN ('pg_catalog', 'information_schema') AND n.nspname || '.' || p.proname <> ALL($1)`, definerInventory))
	add("PUBLIC can execute: ", column(t, e, `SELECT n.nspname || '.' || p.proname FROM pg_proc p JOIN pg_namespace n ON n.oid = p.pronamespace
	  WHERE n.nspname IN ('app', 'ops', 'audit') AND (p.proacl IS NULL OR EXISTS (SELECT 1 FROM aclexplode(p.proacl) x WHERE x.grantee = 0))`))
	add("PUBLIC has a table privilege: ", column(t, e, `SELECT c.relname FROM pg_class c, aclexplode(c.relacl) x WHERE c.relnamespace IN ('public'::regnamespace, 'platform'::regnamespace) AND x.grantee = 0`))
	return v
}

func TestRoleCatalogue(t *testing.T) {
	e := setup(t)
	if v := violations(t, e); len(v) > 0 {
		t.Fatalf("catalogue violations:\n%s", strings.Join(v, "\n"))
	}
	if got := column(t, e, `SELECT rolname FROM pg_roles WHERE rolbypassrls AND rolname LIKE 'draqen\_%'`); len(got) != 0 {
		t.Fatalf("BYPASSRLS roles: %v", got)
	}
	for _, r := range append(append([]string{}, runtimeRoles...), append(modeRoles, "draqen_definer")...) {
		if n := column(t, e, `SELECT rolname FROM pg_roles WHERE rolname = $1`, r); len(n) != 1 {
			t.Errorf("role %s missing", r)
		}
	}
	// the migration role cannot create roles, so the migration itself created none: the roles came from the script
	if got := column(t, e, `SELECT rolname FROM pg_roles WHERE rolname = 'draqen_migrate' AND rolcreaterole`); len(got) != 0 {
		t.Fatalf("draqen_migrate must not be able to create roles: %v", got)
	}
	for _, f := range definerInventory {
		if got := column(t, e, `SELECT n.nspname || '.' || p.proname FROM pg_proc p JOIN pg_namespace n ON n.oid = p.pronamespace WHERE p.prosecdef AND n.nspname || '.' || p.proname = $1`, f); len(got) != map[bool]int{false: 1, true: 2}[f == "audit.write"] { // audit.write has the payload overload (U69)
			t.Errorf("definer function %s missing", f)
		}
	}
}

// Every violation class is detected: each mutation breaks one rule and the catalogue check must name it.
func TestCatalogueMutationsAreCaught(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	su := e.conn(t, "postgres", "draqen")
	for _, m := range []struct{ brk, fix, want string }{
		{"ALTER ROLE draqen_app BYPASSRLS", "ALTER ROLE draqen_app NOBYPASSRLS", "privileged attribute: draqen_app"},
		{"ALTER ROLE draqen_system SUPERUSER", "ALTER ROLE draqen_system NOSUPERUSER", "privileged attribute: draqen_system"},
		{"ALTER ROLE draqen_worker INHERIT", "ALTER ROLE draqen_worker NOINHERIT", "must be NOINHERIT: draqen_worker"},
		{"ALTER ROLE draqen_bulk_import LOGIN", "ALTER ROLE draqen_bulk_import NOLOGIN", "mode role can log in: draqen_bulk_import"},
		{"GRANT draqen_app TO draqen_system", "REVOKE draqen_app FROM draqen_system", "unexpected membership: draqen_app>draqen_system"},
		{"GRANT draqen_support_access TO draqen_app", "REVOKE draqen_support_access FROM draqen_app", "unexpected membership: draqen_support_access>draqen_app"},
		{"ALTER TABLE jobs NO FORCE ROW LEVEL SECURITY", "ALTER TABLE jobs FORCE ROW LEVEL SECURITY", "tenant table without FORCE RLS: jobs"},
		{"GRANT EXECUTE ON FUNCTION ops.next_sync_id(int) TO PUBLIC", "REVOKE EXECUTE ON FUNCTION ops.next_sync_id(int) FROM PUBLIC", "PUBLIC can execute: ops.next_sync_id"},
		{"ALTER FUNCTION audit.write(text, text, text, text, uuid, jsonb) RESET search_path", "ALTER FUNCTION audit.write(text, text, text, text, uuid, jsonb) SET search_path = pg_catalog, audit", "definer function not locked down: audit.write"},
		{"ALTER FUNCTION ops.next_sync_id(int) OWNER TO draqen_migrate", "ALTER FUNCTION ops.next_sync_id(int) OWNER TO draqen_definer", "definer function not locked down: ops.next_sync_id"},
		{"GRANT SELECT ON jobs TO PUBLIC", "REVOKE SELECT ON jobs FROM PUBLIC", "PUBLIC has a table privilege: jobs"},
		{"CREATE FUNCTION ops.rogue() RETURNS int LANGUAGE sql SECURITY DEFINER SET search_path = pg_catalog AS 'SELECT 1'", "DROP FUNCTION ops.rogue()", "outside the inventory: ops.rogue"},
	} {
		if _, err := su.Exec(ctx, m.brk); err != nil {
			t.Fatalf("%s: %v", m.brk, err)
		}
		v := strings.Join(violations(t, e), "\n")
		if _, err := su.Exec(ctx, m.fix); err != nil {
			t.Fatalf("%s: %v", m.fix, err)
		}
		if !strings.Contains(v, m.want) {
			t.Errorf("%s: want a violation %q, got:\n%s", m.brk, m.want, v)
		}
	}
	if v := violations(t, e); len(v) > 0 {
		t.Fatalf("not restored: %v", v)
	}
	_ = fmt.Sprint
}
