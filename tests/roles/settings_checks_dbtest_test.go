//go:build dbtest

package roles

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"testing"
)

// sCheck is one proof about the settings tables. It returns "" when the property holds and a message when it does not, so the mutation test can
// run every check against a deliberately broken schema and require that at least one of them fails (F00-U96).
type sCheck struct {
	name string
	run  func(e *env, t testing.TB) string
}

const effSQL = `SELECT s FROM (
  SELECT p || '(' || CASE WHEN count(*) = (SELECT count(*) FROM pg_attribute WHERE attrelid = $2::regclass AND attnum > 0 AND NOT attisdropped) THEN '*'
    ELSE string_agg(a.attname, ',' ORDER BY a.attnum) END || ')' AS s
  FROM unnest(ARRAY['SELECT', 'INSERT', 'UPDATE', 'REFERENCES']) p, pg_attribute a
  WHERE a.attrelid = $2::regclass AND a.attnum > 0 AND NOT a.attisdropped AND has_column_privilege($1, $2::regclass, a.attname, p) GROUP BY p
  UNION ALL SELECT p FROM unnest(ARRAY['DELETE', 'TRUNCATE', 'TRIGGER']) p WHERE has_table_privilege($1, $2::regclass, p)) x`

// settingGrants is the complete list of privileges any draqen role holds on the two tables (role, object, privilege); the owner is excluded.
var settingGrants = map[string]string{
	"draqen_app|settings":     "DELETE INSERT(*) SELECT(*) UPDATE(value,is_locked,locked_by_id,version,updated_by_id)",
	"draqen_app|setting_defs": "SELECT(*)",
}

func effective(e *env, t testing.TB, role, rel string) string {
	rows, err := e.conn(t, "postgres", "draqen").Query(context.Background(), effSQL, role, rel)
	if err != nil {
		return "ERR " + err.Error()
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			return "ERR " + err.Error()
		}
		out = append(out, s)
	}
	sort.Strings(out)
	return strings.Join(out, " ")
}

func grantsCheck(e *env, t testing.TB) string {
	var bad []string
	roles := column(t, e, `SELECT rolname FROM pg_roles WHERE rolname LIKE 'draqen\_%' AND rolname NOT IN ('draqen_migrate', 'draqen_owner')`)
	for _, rel := range []string{"settings", "setting_defs"} {
		for _, r := range roles {
			if got, want := effective(e, t, r, rel), settingGrants[r+"|"+rel]; got != want {
				bad = append(bad, fmt.Sprintf("%s on %s: has [%s], want [%s]", r, rel, got, want))
			}
		}
		pub := column(t, e, `SELECT 'public' FROM pg_class c, aclexplode(c.relacl) a WHERE c.oid = $1::regclass AND a.grantee = 0
		  UNION ALL SELECT 'public' FROM pg_attribute x, aclexplode(x.attacl) a WHERE x.attrelid = $1::regclass AND a.grantee = 0`, rel)
		if len(pub) > 0 {
			bad = append(bad, "PUBLIC holds a privilege on "+rel)
		}
	}
	return strings.Join(bad, "; ")
}

func scalarOf(e *env, t testing.TB, sql string, args ...any) string {
	var s string
	if err := e.conn(t, "postgres", "draqen").QueryRow(context.Background(), sql, args...).Scan(&s); err != nil {
		return "ERR " + err.Error()
	}
	return s
}

func structCheck(name, sql, want string, args ...any) sCheck {
	return sCheck{name, func(e *env, t testing.TB) string {
		if got := scalarOf(e, t, sql, args...); got != want {
			return fmt.Sprintf("%s: got %q, want %q", name, got, want)
		}
		return ""
	}}
}

const uniq = `SELECT count(*)::text FROM pg_constraint k WHERE k.conrelid = 'settings'::regclass AND k.contype = 'u' AND (SELECT string_agg(a.attname, ',' ORDER BY x.ord)
  FROM unnest(k.conkey) WITH ORDINALITY x(n, ord) JOIN pg_attribute a ON a.attrelid = k.conrelid AND a.attnum = x.n) = $1`

var structural = []sCheck{
	structCheck("settings has ENABLE and FORCE row level security", `SELECT relrowsecurity::text || relforcerowsecurity::text FROM pg_class WHERE oid = 'settings'::regclass`, "truetrue"),
	structCheck("settings has exactly the DEC-1 policy", `SELECT string_agg(policyname || ':' || cmd || ':' || permissive || ':' || roles::text || ':' || qual || ':' || with_check, '|') FROM pg_policies WHERE tablename = 'settings'`,
		"ws_isolation:ALL:PERMISSIVE:{public}:"+canon+":"+canon),
	structCheck("UNIQUE (workspace_id, id)", uniq, "1", "workspace_id,id"),
	structCheck("UNIQUE scope key", uniq, "1", "workspace_id,scope_type,scope_id,key"),
	structCheck("setting_defs is instance-only", `SELECT count(*)::text FROM pg_attribute WHERE attrelid = 'setting_defs'::regclass AND attname = 'workspace_id' AND NOT attisdropped`, "0"),
	structCheck("the key reference restricts (keys are never dropped)", `SELECT confdeltype::text FROM pg_constraint WHERE conrelid = 'settings'::regclass AND contype = 'f'`, "a"),
	structCheck("scope_type is limited by a CHECK", `SELECT count(*)::text FROM pg_constraint WHERE conrelid = 'settings'::regclass AND contype = 'c' AND pg_get_constraintdef(oid) LIKE '%scope_type = ANY%'`, "1"),
	structCheck("both lookup indexes exist", `SELECT count(*)::text FROM pg_indexes WHERE tablename = 'settings' AND (indexdef LIKE '%(workspace_id, scope_type, scope_id)' OR indexdef LIKE '%(workspace_id, key)')`, "2"),
	structCheck("the guard is an invoker function with a pinned search_path nobody may execute",
		`SELECT prosecdef::text || (proconfig::text LIKE '%search_path=pg_catalog%')::text || has_function_privilege('draqen_app', oid, 'EXECUTE')::text || coalesce((SELECT bool_or(a.grantee = 0) FROM aclexplode(proacl) a), true)::text
		 FROM pg_proc WHERE proname = 'settings_guard'`, "falsetruefalsefalse"),
	{"grants are exactly the PR table", grantsCheck},
}

const canon = `(workspace_id = (NULLIF(current_setting('app.workspace_id'::text, true), ''::text))::uuid)`

func runChecks(e *env, t testing.TB, list []sCheck) (failed []string) {
	for _, c := range list {
		if msg := c.run(e, t); msg != "" {
			failed = append(failed, c.name+": "+msg)
		}
	}
	return failed
}
