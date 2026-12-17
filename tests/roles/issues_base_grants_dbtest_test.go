//go:build dbtest

package roles

import (
	_ "embed"
	"strings"
	"testing"
)

//go:embed testdata/issues_grants.tsv
var issuesGrants string

//go:embed testdata/issues_grants_definer.tsv
var issuesGrantsDefiner string

// F04-U50: draqen_app holds exactly the column privileges of issues_grants.tsv, draqen_definer exactly those of issues_grants_definer.tsv (issues.reassign_user and the triggers it fires),
// no other role holds anything (rows of the shared matrix, TestGrantMatrix and TestEveryRelationIsAccountedFor). The mode roles hold no table privilege.
func init() {
	cols := map[string][]string{}
	for _, f := range parseTSV(issuesColumns, 6) {
		cols[f[0]] = append(cols[f[0]], f[1])
	}
	definer := map[string][]string{}
	for _, g := range parseTSV(issuesGrantsDefiner, 5) {
		definer[g[0]] = g[1:]
	}
	for _, g := range parseTSV(issuesGrants, 5) {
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
		dg := definer[t]
		if dg == nil {
			dg = []string{"-", "-", "-", "no"}
		}
		for i, priv := range []string{"SELECT", "INSERT", "UPDATE"} {
			allowed := map[string]bool{}
			for _, c := range identityColList(cols[t], dg[i]) {
				allowed[c] = true
			}
			for _, c := range cols[t] {
				matrix = append(matrix, want{"draqen_definer", t, priv, c, allowed[c]})
			}
		}
		matrix = append(matrix, want{role: "draqen_definer", rel: t, priv: "DELETE", allowed: dg[3] == "yes"})
		for _, r := range []string{"draqen_worker", "draqen_system", "draqen_authn", "draqen_public", "draqen_reporting", "draqen_rollup", "draqen_instance", "draqen_bulk_import", "draqen_security_assign", "draqen_security_override"} {
			for _, priv := range []string{"SELECT", "INSERT", "UPDATE", "DELETE"} {
				matrix = append(matrix, want{role: r, rel: t, priv: priv})
			}
		}
	}
}

func issuesGrantProblems(t testing.TB, e *env) []string {
	tables := issuesTables()
	rel := column(t, e, `SELECT c.relname || ' ' || coalesce(r.rolname, 'PUBLIC') || ' ' || x.privilege_type FROM pg_class c, aclexplode(c.relacl) x LEFT JOIN pg_roles r ON r.oid = x.grantee
	  WHERE c.relnamespace = 'public'::regnamespace AND c.relname = ANY($1) AND x.grantee <> c.relowner AND coalesce(r.rolname, 'PUBLIC') NOT IN ('draqen_app', 'draqen_definer')`, tables)
	col := column(t, e, `SELECT c.relname || '.' || a.attname || ' ' || coalesce(r.rolname, 'PUBLIC') FROM pg_class c JOIN pg_attribute a ON a.attrelid = c.oid, aclexplode(a.attacl) x LEFT JOIN pg_roles r ON r.oid = x.grantee
	  WHERE c.relnamespace = 'public'::regnamespace AND c.relname = ANY($1) AND coalesce(r.rolname, 'PUBLIC') NOT IN ('draqen_app', 'draqen_definer')`, tables)
	out := append(rel, col...)
	// a grant option, a PUBLIC entry or a privilege outside SELECT, INSERT, UPDATE, DELETE on a table
	out = append(out, column(t, e, `SELECT c.relname || ' ' || coalesce(r.rolname, 'PUBLIC') || ' ' || x.privilege_type || CASE WHEN x.is_grantable THEN ' with grant option' ELSE '' END
	  FROM pg_class c, aclexplode(c.relacl) x LEFT JOIN pg_roles r ON r.oid = x.grantee WHERE c.relname = ANY($1) AND x.grantee <> c.relowner AND (x.is_grantable OR x.privilege_type NOT IN ('SELECT', 'INSERT', 'UPDATE', 'DELETE'))`, tables)...)
	return out
}

func TestIssuesHasNoGrantOutsideTheMatrix(t *testing.T) {
	e := setup(t)
	for _, p := range issuesGrantProblems(t, e) {
		t.Error(p)
	}
	for _, sch := range []string{"issues", "security"} {
		if got := column(t, e, `SELECT coalesce(r.rolname, 'PUBLIC') || ' ' || x.privilege_type FROM pg_namespace n, aclexplode(n.nspacl) x LEFT JOIN pg_roles r ON r.oid = x.grantee WHERE n.nspname = $1 AND x.grantee <> n.nspowner ORDER BY 1`, sch); strings.Join(got, ",") != "draqen_app USAGE,draqen_worker USAGE" && !(sch == "issues" && strings.Join(got, ",") == "draqen_app USAGE,draqen_definer USAGE,draqen_worker USAGE") {
			t.Errorf("schema %s grants: %v", sch, got)
		}
	}
	for _, sch := range []string{"issues", "security"} {
		if got := column(t, e, `SELECT p.proname FROM pg_proc p, aclexplode(coalesce(p.proacl, acldefault('f', p.proowner))) x WHERE p.pronamespace = $1::regnamespace AND x.grantee = 0`, sch); len(got) != 0 {
			t.Errorf("functions of %s executable by PUBLIC: %v", sch, got)
		}
	}
	if got := column(t, e, `SELECT DISTINCT p.proname FROM pg_proc p, aclexplode(p.proacl) x WHERE p.pronamespace IN ('issues'::regnamespace, 'security'::regnamespace) AND x.grantee <> p.proowner AND x.grantee <> 'draqen_app'::regrole`); len(got) != 0 {
		t.Errorf("functions of issues and security executable by a role other than draqen_app: %v", got)
	}
	if got := column(t, e, `SELECT p.pronamespace::regnamespace::text || '.' || p.proname FROM pg_proc p WHERE p.pronamespace IN ('issues'::regnamespace, 'security'::regnamespace) AND p.prosecdef`); strings.Join(got, ",") != "issues.reassign_user" {
		t.Errorf("definer functions of issues and security: %v", got)
	}
	if got := column(t, e, `SELECT p.proname FROM pg_proc p WHERE p.pronamespace = 'security'::regnamespace AND p.provolatile <> 's'`); len(got) != 0 {
		t.Errorf("security functions that are not STABLE: %v", got)
	}
}

// Grant mutations: a privilege for a role that holds none, a widened column grant, a grant option and a PUBLIC grant are each found.
func TestIssuesGrantMutationsAreCaught(t *testing.T) {
	e := setup(t)
	su := e.conn(t, "postgres", "draqen")
	for _, brk := range []string{`GRANT SELECT ON issues TO draqen_worker`, `GRANT UPDATE (created_by_id) ON issues TO draqen_app`, `GRANT SELECT ON files TO PUBLIC`,
		`GRANT DELETE ON issue_events TO draqen_app`, `GRANT SELECT ON issue_stats TO draqen_system`} {
		if _, err := su.Exec(bg(), brk); err != nil {
			t.Fatal(err)
		}
	}
	if got := issuesGrantProblems(t, e); len(got) < 3 {
		t.Errorf("grant mutations caught by the table scan: %v", got)
	}
	for _, w := range []want{{"draqen_app", "issues", "UPDATE", "created_by_id", false}, {"draqen_app", "issue_events", "DELETE", "", false}, {"draqen_worker", "issues", "SELECT", "", false}} {
		if e.has(t, w) == w.allowed {
			t.Errorf("a widened grant was not caught by the matrix: %+v", w)
		}
	}
}
