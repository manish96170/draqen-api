//go:build dbtest

package roles

import (
	"context"
	"strings"
	"testing"
)

// The definer interfaces of the limiter (D3) and of the relay and consumers (D4), from migration 20260101000520: one function per operation, each
// executable by exactly one runtime role. interfaceViolations proves it from the catalogue; the mutation test shows every rule can fail.
type ifn struct{ sig, grantee, md5 string }

var interfaceFns = []ifn{
	{"ops.limiter_merge_bucket(uuid, text, text, text, double precision, double precision, double precision)", "draqen_system", "7cf2292bc53e72f24173312de3aa9eeb"},
	{"ops.limiter_read_bucket(uuid, text, text, text)", "draqen_system", "681997f27ab8b4e86fff3735fe0e64d1"},
	{"ops.read_outbox_envelope(uuid, timestamptz)", "draqen_app", "ae4e67754b2553518beb5e239685e5ee"},
	{"ops.claim_consumer_inbox(text, uuid)", "draqen_app", "327a8531471dd5c439d7888da9fa514f"},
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
		var sum string
		err := su.QueryRow(ctx, `SELECT p.prosecdef, p.proowner::regrole::text, coalesce(p.proconfig, '{}'),
		  p.proacl IS NULL OR EXISTS (SELECT 1 FROM aclexplode(p.proacl) x WHERE x.grantee = 0),
		  coalesce((SELECT array_agg(DISTINCT x.grantee::regrole::text) FROM aclexplode(p.proacl) x WHERE x.grantee <> 0), '{}'),
		  md5(btrim(regexp_replace(p.prosrc, '\s+', ' ', 'g')))
		  FROM pg_proc p WHERE p.oid = to_regprocedure($1)`, f.sig).Scan(&secdef, &owner, &cfg, &public, &who, &sum)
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
		if sum != f.md5 {
			v = append(v, "body differs from the reviewed one: "+f.sig)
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
	chk := func(msg, sql string, args ...any) {
		var bad bool
		if err := su.QueryRow(ctx, sql, args...).Scan(&bad); err != nil || bad {
			v = append(v, msg)
		}
	}
	chk("policy expression differs: limiter_definer", `SELECT NOT EXISTS (SELECT 1 FROM pg_policies WHERE tablename = 'rate_limit_buckets' AND policyname = 'limiter_definer' AND cmd = 'ALL' AND qual = 'true' AND with_check = 'true')`)
	chk("policy expression differs: definer_tenant_envelope", `SELECT NOT EXISTS (SELECT 1 FROM pg_policies WHERE tablename = 'outbox' AND policyname = 'definer_tenant_envelope' AND qual = $1)`, tenantPredicate)
	chk("system role has a privilege on rate_limit_buckets", `SELECT has_any_column_privilege('draqen_system', 'public.rate_limit_buckets', 'SELECT,INSERT,UPDATE,REFERENCES') OR has_table_privilege('draqen_system', 'public.rate_limit_buckets', 'DELETE,TRUNCATE')`)
	chk("a policy of rate_limit_buckets names the system role", `SELECT EXISTS (SELECT 1 FROM pg_policies WHERE tablename = 'rate_limit_buckets' AND policyname <> 'system_buckets' AND 'draqen_system' = ANY (roles::text[]))`)
	chk("limiter_definer policy missing", `SELECT NOT EXISTS (SELECT 1 FROM pg_policies WHERE tablename = 'rate_limit_buckets' AND policyname = 'limiter_definer' AND roles = '{draqen_definer}')`)
	chk("app role has a privilege on outbox beyond INSERT", `SELECT has_any_column_privilege('draqen_app', 'public.outbox', 'SELECT,UPDATE,REFERENCES') OR has_table_privilege('draqen_app', 'public.outbox', 'DELETE,TRUNCATE')`)
	chk("app role has a privilege on consumer_inbox", `SELECT has_any_column_privilege('draqen_app', 'public.consumer_inbox', 'SELECT,INSERT,UPDATE,REFERENCES') OR has_table_privilege('draqen_app', 'public.consumer_inbox', 'DELETE,TRUNCATE')`)
	chk("definer_tenant_envelope policy missing", `SELECT NOT EXISTS (SELECT 1 FROM pg_policies WHERE tablename = 'outbox' AND policyname = 'definer_tenant_envelope' AND roles = '{draqen_definer}' AND cmd = 'SELECT')`)
	chk("system role may insert a tenant outbox row or move a row", `SELECT has_column_privilege('draqen_system', 'public.outbox', 'workspace_id', 'UPDATE') OR has_column_privilege('draqen_system', 'public.outbox', 'envelope', 'UPDATE')`)
	return v
}

// tenantPredicate is the deparsed predicate of policy definer_tenant_envelope: the row workspace is the workspace of the context setting.
const tenantPredicate = "(workspace_id = (NULLIF(current_setting('app.workspace_id'::text, true), ''::text))::uuid)"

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
