//go:build dbtest

package roles

import (
	"context"
	"fmt"
	"strings"
	"testing"
)

const (
	userExpr  = `(user_id = (NULLIF(current_setting('app.user_id'::text, true), ''::text))::uuid)`
	cursorSQL = `SELECT string_agg(policyname || ':' || cmd || ':' || permissive || ':' || roles::text || ':' || qual || ':' || with_check, '|' ORDER BY policyname) FROM pg_policies WHERE tablename = 'user_cursors'`
)

// The complete list of privileges any draqen role holds on user_cursors; the owner is excluded. Nobody else has anything.
var cursorGrants = map[string]string{"draqen_app|user_cursors": "INSERT(*) SELECT(*) UPDATE(seq)"}

func cursorGrantsCheck(e *env, t testing.TB) string {
	var bad []string
	for _, r := range column(t, e, `SELECT rolname FROM pg_roles WHERE rolname LIKE 'draqen\_%' AND rolname NOT IN ('draqen_migrate', 'draqen_owner')`) {
		if got, want := effective(e, t, r, "user_cursors"), cursorGrants[r+"|user_cursors"]; got != want {
			bad = append(bad, fmt.Sprintf("%s: has [%s], want [%s]", r, got, want))
		}
	}
	if pub := column(t, e, `SELECT 'public' FROM pg_class c, aclexplode(c.relacl) a WHERE c.oid = 'user_cursors'::regclass AND a.grantee = 0
	  UNION ALL SELECT 'public' FROM pg_attribute x, aclexplode(x.attacl) a WHERE x.attrelid = 'user_cursors'::regclass AND a.grantee = 0`); len(pub) > 0 {
		bad = append(bad, "PUBLIC holds a privilege")
	}
	return strings.Join(bad, "; ")
}

func cursorUniq(cols string) sCheck {
	return structCheck("UNIQUE ("+cols+")", `SELECT count(*)::text FROM pg_constraint k WHERE k.conrelid = 'user_cursors'::regclass AND k.contype IN ('u', 'p') AND (SELECT string_agg(a.attname, ',' ORDER BY x.ord)
	  FROM unnest(k.conkey) WITH ORDINALITY x(n, ord) JOIN pg_attribute a ON a.attrelid = k.conrelid AND a.attnum = x.n) = $1`, "1", cols)
}

var cursorStructure = []sCheck{
	structCheck("user_cursors has ENABLE and FORCE row level security", `SELECT relrowsecurity::text || relforcerowsecurity::text FROM pg_class WHERE oid = 'user_cursors'::regclass`, "truetrue"),
	structCheck("exactly the DEC-1 policy and a restrictive per-user policy", cursorSQL,
		"user_only:ALL:RESTRICTIVE:{draqen_app,draqen_worker}:"+userExpr+":"+userExpr+"|ws_isolation:ALL:PERMISSIVE:{public}:"+canon+":"+canon),
	cursorUniq("workspace_id,user_id"), cursorUniq("workspace_id,id"),
	structCheck("seq stays positive (CHECK)", `SELECT count(*)::text FROM pg_constraint WHERE conrelid = 'user_cursors'::regclass AND contype = 'c' AND pg_get_constraintdef(oid) LIKE '%seq > 0%'`, "1"),
	structCheck("the trigger is enabled on INSERT and UPDATE, before the row", `SELECT string_agg(tgname || tgenabled::text || tgtype::text, ',') FROM pg_trigger WHERE tgrelid = 'user_cursors'::regclass AND NOT tgisinternal`, "cursor_must_growO23"),
	structCheck("the trigger function is an invoker function with a pinned search_path nobody may execute",
		`SELECT prosecdef::text || (proconfig::text LIKE '%search_path=pg_catalog%')::text || has_function_privilege('draqen_app', oid, 'EXECUTE')::text || coalesce((SELECT bool_or(a.grantee = 0) FROM aclexplode(proacl) a), true)::text
		 FROM pg_proc WHERE proname = 'user_cursor_must_grow'`, "falsetruefalsefalse"),
	{"grants are exactly the PR table", cursorGrantsCheck},
}

var cursorChecks = append(append([]sCheck{}, cursorStructure...),
	sCheck{"no cross-read between users, workspaces and bare sessions", isolationCheck},
	sCheck{"forged writes are refused or have no effect", forgeryCheck},
	sCheck{"the trigger fixes the start value and the step", triggerCheck},
	sCheck{"a hidden cursor id cannot be probed through the unique index", idOracleCheck},
	sCheck{"keep and increment at the bigint maximum", maxCheck},
	sCheck{"the cursor never allocates a sync_id nor writes a shared row", noSyncCheck},
	sCheck{"bump, read and since on the real roles; savepoint rollback; concurrency", apiCheck})

// F00-U65: every property of the table on the real roles and the real migration tree.
func TestUserCursorTable(t *testing.T) {
	e := setup(t)
	for _, c := range cursorChecks {
		if msg := c.run(e, t); msg != "" {
			t.Errorf("%s: %s", c.name, msg)
		}
	}
	for _, r := range column(t, e, `SELECT rolname FROM pg_roles WHERE rolname LIKE 'draqen\_%' AND rolname NOT IN ('draqen_migrate', 'draqen_owner')`) {
		t.Logf("GRANT %-16s user_cursors %s", r, effective(e, t, r, "user_cursors"))
	}
}

func TestUserCursorSecondApplyIsNoop(t *testing.T) {
	e := setup(t)
	if n := e.migrateUp(t); n != 0 {
		t.Fatalf("second apply ran %d files", n)
	}
	if n := column(t, e, `SELECT version::text FROM platform.schema_migrations WHERE version = 20260101000700`); len(n) != 1 {
		t.Fatalf("the user cursor migration is recorded %d times", len(n))
	}
}

// Self-test (RULE 53): each mutation weakens one guard of the migration; the checks must fail for it and pass again after the repair.
func TestUserCursorChecksKillMutations(t *testing.T) {
	e := setup(t)
	su := e.conn(t, "postgres", "draqen")
	if bad := runChecks(e, t, cursorChecks); len(bad) != 0 {
		t.Fatalf("the checks fail on the unmodified schema: %v", bad)
	}
	def := scalarOf(e, t, `SELECT pg_get_functiondef('ops.user_cursor_must_grow()'::regprocedure)`)
	survivors := 0
	for _, m := range cursorMutations {
		if _, err := su.Exec(context.Background(), m.brk, simple); err != nil {
			t.Fatalf("%s: %v", m.name, err)
		}
		bad := runChecks(e, t, cursorChecks)
		if m.fix == restoreGuard {
			m.fix = def
		}
		if _, err := su.Exec(context.Background(), m.fix, simple); err != nil {
			t.Fatalf("repair of %s: %v", m.name, err)
		}
		if len(bad) == 0 {
			survivors++
			t.Errorf("SURVIVED %s", m.name)
			continue
		}
		t.Logf("KILLED %-44s by %d check(s), first: %.60s", m.name, len(bad), strings.SplitN(bad[0], ":", 2)[0])
	}
	if bad := runChecks(e, t, cursorChecks); len(bad) != 0 {
		t.Fatalf("schema not restored: %v", bad)
	}
	t.Logf("%d mutations, %d survivors", len(cursorMutations), survivors)
}
