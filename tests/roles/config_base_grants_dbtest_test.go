//go:build dbtest

package roles

import (
	_ "embed"
	"strings"
	"testing"
)

//go:embed testdata/config_grants.tsv
var configGrants string

// definerReads are the only privileges of draqen_definer on the tables of the unit (instance rows and active domains, migration 20261210050800).
var definerReads = map[string]string{"blueprints": "all", "blueprint_versions": "all", "branding": "all", "custom_domains": "workspace_id,hostname,purpose,status"}

// F03-37: draqen_app holds exactly the column privileges of config_grants.tsv, no role holds anything else (rows of the shared matrix, TestGrantMatrix and TestEveryRelationIsAccountedFor).
func init() {
	cols := map[string][]string{}
	for _, f := range parseTSV(configColumns, 6) {
		cols[f[0]] = append(cols[f[0]], f[1])
	}
	for _, g := range parseTSV(configGrants, 5) {
		t := g[0]
		for i, priv := range []string{"SELECT", "INSERT", "UPDATE"} {
			allowed := map[string]bool{}
			for _, c := range identityColList(cols[t], g[1+i]) {
				allowed[c] = true
			}
			for _, c := range cols[t] {
				matrix = append(matrix, want{"draqen_app", t, priv, c, allowed[c]})
			}
		}
		matrix = append(matrix, want{role: "draqen_app", rel: t, priv: "DELETE", allowed: g[4] == "yes"})
		dr := map[string]bool{}
		for _, c := range identityColList(cols[t], definerReads[t]) {
			dr[c] = true
		}
		for _, c := range cols[t] {
			matrix = append(matrix, want{"draqen_definer", t, "SELECT", c, dr[c]})
		}
		for _, r := range []string{"draqen_worker", "draqen_system", "draqen_authn", "draqen_public", "draqen_reporting", "draqen_definer"} {
			for _, priv := range []string{"SELECT", "INSERT", "UPDATE", "DELETE"} {
				if r == "draqen_definer" && priv == "SELECT" {
					continue
				}
				matrix = append(matrix, want{role: r, rel: t, priv: priv})
			}
		}
	}
}

func configGrantProblems(t testing.TB, e *env) []string {
	tables := configTables()
	rel := column(t, e, `SELECT c.relname || ' ' || coalesce(r.rolname, 'PUBLIC') || ' ' || x.privilege_type FROM pg_class c, aclexplode(c.relacl) x LEFT JOIN pg_roles r ON r.oid = x.grantee
	  WHERE c.relnamespace = 'public'::regnamespace AND c.relname = ANY($1) AND x.grantee <> c.relowner AND coalesce(r.rolname, 'PUBLIC') NOT IN ('draqen_app', 'draqen_definer')`, tables)
	col := column(t, e, `SELECT c.relname || '.' || a.attname || ' ' || coalesce(r.rolname, 'PUBLIC') FROM pg_class c JOIN pg_attribute a ON a.attrelid = c.oid, aclexplode(a.attacl) x LEFT JOIN pg_roles r ON r.oid = x.grantee
	  WHERE c.relnamespace = 'public'::regnamespace AND c.relname = ANY($1) AND coalesce(r.rolname, 'PUBLIC') NOT IN ('draqen_app', 'draqen_definer')`, tables)
	out := append(rel, col...)
	for _, g := range column(t, e, `SELECT c.relname || ' definer ' || x.privilege_type FROM pg_class c, aclexplode(c.relacl) x WHERE c.relname = ANY($1) AND x.grantee = 'draqen_definer'::regrole AND x.privilege_type <> 'SELECT'`, tables) {
		out = append(out, g)
	}
	return out
}

func TestConfigHasNoGrantOutsideTheMatrix(t *testing.T) {
	e := setup(t)
	for _, p := range configGrantProblems(t, e) {
		t.Error(p)
	}
	if got := column(t, e, `SELECT coalesce(r.rolname, 'PUBLIC') || ' ' || x.privilege_type FROM pg_namespace n, aclexplode(n.nspacl) x LEFT JOIN pg_roles r ON r.oid = x.grantee WHERE n.nspname = 'config' AND x.grantee <> n.nspowner ORDER BY 1`); strings.Join(got, ",") != "draqen_app USAGE,draqen_worker USAGE" {
		t.Errorf("schema config grants: %v", got)
	}
	if got := column(t, e, `SELECT p.proname FROM pg_proc p, aclexplode(coalesce(p.proacl, acldefault('f', p.proowner))) x WHERE p.pronamespace = 'config'::regnamespace AND x.grantee = 0`); len(got) != 0 {
		t.Errorf("functions executable by PUBLIC: %v", got)
	}
	if got := column(t, e, `SELECT DISTINCT p.proname FROM pg_proc p, aclexplode(p.proacl) x WHERE p.pronamespace = 'config'::regnamespace AND x.grantee = 'draqen_app'::regrole AND x.grantee <> p.proowner ORDER BY 1`); strings.Join(got, ",") != "branding_public,bump,list_blueprints,resolve_custom_domain" {
		t.Errorf("config functions executable by draqen_app: %v", got)
	}
	if got := column(t, e, `SELECT p.proname FROM pg_proc p WHERE p.pronamespace = 'config'::regnamespace AND p.prosecdef`); strings.Join(got, ",") != "branding_public,list_blueprints,resolve_custom_domain" {
		t.Errorf("definer functions of schema config: %v", got)
	}
}

// statuses (F06-01) is not created here, so its DELETE revoke is not either; nothing of the unit grants DELETE on a table the data model keeps (3.3.2, 3.9 to 3.10, 3.34: archive, not delete).
func TestConfigGrantMutationsAreCaught(t *testing.T) {
	e := setup(t)
	su := e.conn(t, "postgres", "draqen")
	for _, brk := range []string{`GRANT SELECT ON workflow_gates TO draqen_worker`, `GRANT DELETE ON ui_string_overrides TO draqen_definer`, `GRANT SELECT ON languages TO PUBLIC`, `GRANT UPDATE (name) ON blueprint_trusted_keys TO draqen_system`} {
		if _, err := su.Exec(bg(), strings.ReplaceAll(brk, "(name)", "(label)")); err != nil {
			t.Fatal(err)
		}
	}
	if got := configGrantProblems(t, e); len(got) < 4 {
		t.Errorf("grant mutations caught: %v", got)
	}
	w := want{"draqen_app", "custom_field_defs", "DELETE", "", false}
	if _, err := su.Exec(bg(), `GRANT DELETE ON custom_field_defs TO draqen_app`); err != nil {
		t.Fatal(err)
	}
	if e.has(t, w) == w.allowed {
		t.Error("a widened DELETE grant was not caught by the matrix")
	}
}
