//go:build dbtest

package roles

import (
	"context"
	"strings"
	"testing"
)

const resolveSQL = `SELECT count(*), coalesce(string_agg(workspace_id::text || ':' || purpose, ','), '') FROM config.resolve_custom_domain($1)`

// F03-37 (3.25, step 14): the definer function returns the workspace and purpose of an ACTIVE host and nothing else; a host that is pending, disabled or unknown has no row.
func TestConfigResolveCustomDomain(t *testing.T) {
	e := setup(t)
	e.configFixtureRows(t)
	su := e.conn(t, "postgres", "draqen")
	if _, err := su.Exec(context.Background(), `UPDATE custom_domains SET purpose = 'customer_links' WHERE hostname = 'active-`+strings.ReplaceAll(wsB.String(), "-", "")+`.example.test'`); err != nil {
		t.Fatal(err)
	}
	// the caller is a tenant of workspace A or has no context at all: the answer is the same, and workspace B's host resolves for A's session
	for _, state := range []string{wsA.String(), "empty"} {
		tx, done := inRole(e, t, "draqen_app", state)
		for _, c := range []struct {
			host string
			n    int
			want string
		}{
			{"active-" + strings.ReplaceAll(wsA.String(), "-", "") + ".example.test", 1, wsA.String() + ":app"},
			{"ACTIVE-" + strings.ReplaceAll(wsA.String(), "-", "") + ".Example.test", 1, wsA.String() + ":app"},
			{"active-" + strings.ReplaceAll(wsB.String(), "-", "") + ".example.test", 1, wsB.String() + ":customer_links"},
			{"pending-" + strings.ReplaceAll(wsA.String(), "-", "") + ".example.test", 0, ""},
			{"unknown.example.test", 0, ""},
			{"", 0, ""},
		} {
			var n int
			var got string
			if err := tx.QueryRow(context.Background(), resolveSQL, c.host).Scan(&n, &got); err != nil || n != c.n || got != c.want {
				t.Errorf("state %q host %q: %d %q (%v), want %d %q", state, c.host, n, got, err, c.n, c.want)
			}
		}
		done()
	}
	var nul int
	tx, done := inRole(e, t, "draqen_app", wsA.String())
	defer done()
	if err := tx.QueryRow(context.Background(), `SELECT count(*) FROM config.resolve_custom_domain(NULL)`).Scan(&nul); err != nil || nul != 0 {
		t.Errorf("NULL host: %d %v", nul, err)
	}
	if n, _ := try(tx, `SELECT 1 FROM custom_domains WHERE workspace_id = $1`, wsB); n != 0 {
		t.Errorf("the tenant reads another tenant's domains directly: %d", n)
	}
}

// Owner, search path, volatility and the privileges of the definer role and of the callers.
func TestConfigResolveCustomDomainShape(t *testing.T) {
	e := setup(t)
	if got := column(t, e, `SELECT p.proowner::regrole::text || '|' || p.prosecdef::text || '|' || p.provolatile::text || '|' || array_to_string(p.proconfig, ';') FROM pg_proc p WHERE p.oid = 'config.resolve_custom_domain(text)'::regprocedure`); len(got) != 1 ||
		got[0] != "draqen_definer|true|s|search_path=pg_catalog, pg_temp" {
		t.Errorf("function: %v", got)
	}
	for r, want := range map[string]string{"draqen_app": "true", "draqen_worker": "false", "draqen_system": "false", "draqen_authn": "false", "draqen_public": "false", "draqen_reporting": "false"} {
		if got := column(t, e, `SELECT has_function_privilege($1, 'config.resolve_custom_domain(text)', 'EXECUTE')::text`, r); got[0] != want {
			t.Errorf("%s EXECUTE = %s", r, got[0])
		}
	}
	if got := column(t, e, `SELECT a.attname FROM pg_attribute a WHERE a.attrelid = 'custom_domains'::regclass AND a.attnum > 0 AND has_column_privilege('draqen_definer', a.attrelid, a.attnum, 'SELECT') ORDER BY 1`); strings.Join(got, ",") != "hostname,purpose,status,workspace_id" {
		t.Errorf("definer columns: %v", got)
	}
	if got := column(t, e, `SELECT has_table_privilege('draqen_definer', 'custom_domains', 'INSERT')::text || has_table_privilege('draqen_definer', 'custom_domains', 'UPDATE')::text || has_table_privilege('draqen_definer', 'custom_domains', 'DELETE')::text`); got[0] != "falsefalsefalse" {
		t.Errorf("definer writes: %v", got)
	}
}
