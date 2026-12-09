//go:build dbtest

package roles

import (
	"fmt"
	"strings"
	"testing"
)

var identityTenantTables = []string{
	"access_requests", "access_reviews", "api_key_teams", "api_keys", "app_users", "auth_challenges", "auth_realms", "domain_join_rules", "elevations", "group_members",
	"groups", "invitation_teams", "invitations", "issue_shares", "oauth_apps", "oauth_auth_codes", "oauth_auth_requests", "oauth_grants", "oauth_tokens",
	"organization_grants", "role_assignments", "role_permissions", "roles", "saml_certificates", "saml_realm_config", "session_refresh_tokens", "team_closure",
	"team_key_aliases", "team_members", "teams", "user_sessions", "view_as_sessions", "workspace_members", "workspace_organizations",
}

var identityGlobalTables = []string{
	"auth_identities", "auth_signing_keys", "instance_admins", "instance_auth_realms", "instance_sessions", "local_credentials", "oauth_instance_clients",
	"organizations", "permission_atoms", "users", "workspaces",
}

func inList(l []string) string { return "'" + strings.Join(l, "','") + "'" }

// F02-48: the 45 identity tables exist; the 34 tenant tables carry ENABLE and FORCE RLS, the DEC-1 policy, UNIQUE (workspace_id, id) and an
// updated_at trigger where they have the column; the global tables are closed by FORCE RLS or have no grant at all.
func TestIdentityTablesShape(t *testing.T) {
	e := setup(t)
	if got := scalarOf(e, t, `SELECT count(*)::text FROM pg_class WHERE relkind = 'r' AND relnamespace = 'public'::regnamespace AND relname IN (`+inList(append(append([]string{}, identityTenantTables...), identityGlobalTables...))+`)`); got != "45" {
		t.Fatalf("identity tables: %s, want 45", got)
	}
	for _, rel := range identityTenantTables {
		if got := scalarOf(e, t, `SELECT relrowsecurity::text || relforcerowsecurity::text FROM pg_class WHERE oid = $1::regclass`, rel); got != "truetrue" {
			t.Errorf("%s row level security: %s", rel, got)
		}
		want := "ws_isolation:ALL:PERMISSIVE:" + canon + ":" + canon
		if rel == "user_sessions" {
			want += "|own_or_admin:ALL:RESTRICTIVE:"
		}
		got := scalarOf(e, t, `SELECT string_agg(policyname || ':' || cmd || ':' || permissive || ':' || CASE WHEN permissive = 'PERMISSIVE' THEN qual || ':' || with_check ELSE '' END, '|' ORDER BY policyname) FROM pg_policies WHERE tablename = $1`, rel)
		if rel == "user_sessions" {
			want = "own_or_admin:ALL:RESTRICTIVE:|" + strings.TrimSuffix(want, "|own_or_admin:ALL:RESTRICTIVE:")
		}
		if got != want {
			t.Errorf("%s policies: %s", rel, got)
		}
		if got := scalarOf(e, t, `SELECT count(*)::text FROM pg_constraint k WHERE k.conrelid = $1::regclass AND k.contype IN ('u', 'p') AND (SELECT string_agg(a.attname, ',' ORDER BY x.ord)
		  FROM unnest(k.conkey) WITH ORDINALITY x(n, ord) JOIN pg_attribute a ON a.attrelid = k.conrelid AND a.attnum = x.n) = 'workspace_id,id'`, rel); got != "1" {
			t.Errorf("%s: UNIQUE (workspace_id, id) count %s", rel, got)
		}
		if got := scalarOf(e, t, `SELECT count(*)::text FROM pg_attribute WHERE attrelid = $1::regclass AND attname = 'updated_at' AND NOT attisdropped`, rel); got == "1" {
			if trg := scalarOf(e, t, `SELECT count(*)::text FROM pg_trigger WHERE tgrelid = $1::regclass AND tgname = 'touch_updated_at'`, rel); trg != "1" {
				t.Errorf("%s has updated_at without its trigger", rel)
			}
		}
	}
	for _, rel := range []string{"users", "workspaces", "auth_identities", "local_credentials", "organizations"} {
		if got := scalarOf(e, t, `SELECT relrowsecurity::text || relforcerowsecurity::text FROM pg_class WHERE oid = $1::regclass`, rel); got != "truetrue" {
			t.Errorf("%s row level security: %s", rel, got)
		}
	}
	for _, rel := range []string{"local_credentials", "auth_signing_keys", "instance_admins", "instance_auth_realms", "instance_sessions", "oauth_instance_clients", "auth_challenges"} {
		if got := scalarOf(e, t, fmt.Sprintf(`SELECT coalesce(has_any_column_privilege('draqen_app', '%s'::regclass, 'SELECT,INSERT,UPDATE'), false)::text || has_table_privilege('draqen_app', '%s'::regclass, 'DELETE')::text`, rel, rel)); got != "falsefalse" {
			t.Errorf("draqen_app has a privilege on %s: %s", rel, got)
		}
	}
	for _, rel := range []string{"permission_atoms", "organizations", "workspace_organizations", "auth_identities"} {
		if got := scalarOf(e, t, fmt.Sprintf(`SELECT has_any_column_privilege('draqen_app', '%s'::regclass, 'SELECT')::text || has_any_column_privilege('draqen_app', '%s'::regclass, 'INSERT,UPDATE')::text`, rel, rel)); got != "truefalse" {
			t.Errorf("%s should be read-only for draqen_app: %s", rel, got)
		}
	}
}

// The secret and hash columns are never readable by the app role.
func TestIdentitySecretColumnsUnreadable(t *testing.T) {
	e := setup(t)
	for rel, col := range map[string]string{"auth_realms": "secret_enc", "saml_certificates": "private_key_enc", "api_keys": "key_hash", "invitations": "token_hash",
		"oauth_apps": "client_secret_hash", "oauth_tokens": "token_hash", "oauth_auth_codes": "code_hash", "oauth_auth_requests": "request_hash", "session_refresh_tokens": "token_hash"} {
		if got := scalarOf(e, t, fmt.Sprintf(`SELECT has_column_privilege('draqen_app', '%s', '%s', 'SELECT')::text || has_column_privilege('draqen_app', '%s', '%s', 'UPDATE')::text`, rel, col, rel, col)); got != "falsefalse" {
			t.Errorf("draqen_app reads or updates %s.%s: %s", rel, col, got)
		}
	}
	for rel, col := range map[string]string{"api_keys": "key_hash", "invitations": "token_hash", "oauth_tokens": "token_hash"} {
		if got := scalarOf(e, t, fmt.Sprintf(`SELECT has_column_privilege('draqen_app', '%s', '%s', 'INSERT')::text`, rel, col)); got != "true" {
			t.Errorf("draqen_app cannot insert %s.%s", rel, col)
		}
	}
	if n := e.migrateUp(t); n != 0 {
		t.Errorf("second apply ran %d files", n)
	}
}

func isIdentityRelation(r string) bool {
	for _, l := range [][]string{identityTenantTables, identityGlobalTables} {
		for _, x := range l {
			if x == r {
				return true
			}
		}
	}
	return false
}
