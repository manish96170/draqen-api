package main

import (
	"strings"
	"testing"
)

func TestRoleAndGrantMatrix(t *testing.T) {
	cases := []struct{ sql, want string }{
		{"CREATE ROLE draqen_app LOGIN IN ROLE neon_superuser;", "role-privilege"},
		{"CREATE ROLE draqen_app LOGIN IN GROUP pg_read_all_data;", "role-privilege"},
		{"CREATE ROLE draqen_app NOLOGIN ROLE neon_superuser;", "role-privilege"},
		{"CREATE ROLE x ADMIN draqen_app;", "role-privilege"},
		{"CREATE ROLE x PASSWORD 'secret';", "role-privilege"},
		{"CREATE ROLE x CREATEDB;", "role-privilege"},
		{"ALTER ROLE draqen_bulk_import LOGIN;", "role-privilege"},
		{"ALTER ROLE draqen_worker INHERIT;", "role-privilege"},
		{"ALTER ROLE draqen_app SET app.workspace_id = 'x';", "role-privilege"},
		{"GRANT neon_superuser TO draqen_app;", "grant-role"},
		{"GRANT draqen_app TO draqen_worker WITH ADMIN OPTION;", "grant-role"},
		{"GRANT draqen_app TO draqen_worker WITH ADMIN TRUE;", "grant-role"},
		{"GRANT draqen_app TO draqen_worker GRANTED BY postgres;", "grant-role"},
		{"GRANT draqen_app TO draqen_worker, evil;", "grant-role"},
		{"GRANT draqen_app, neon_superuser TO draqen_worker;", "grant-role"},
		{"GRANT draqen_security_override TO draqen_app;", "grant-role"},
		{"GRANT draqen_app TO draqen_worker WITH SET", "grant-role"},
		{"CREATE ROLE draqen_app LOGIN NOSUPERUSER NOBYPASSRLS INHERIT CONNECTION LIMIT 5;", ""},
		{"CREATE ROLE draqen_worker LOGIN NOINHERIT IN ROLE draqen_app;", ""},
		{"CREATE ROLE draqen_system LOGIN IN ROLE draqen_worker;", "role-privilege"},
		{"CREATE ROLE draqen_worker LOGIN NOINHERIT;", ""},
		{"CREATE ROLE draqen_bulk_import NOLOGIN;", ""},
		{"GRANT draqen_app TO draqen_worker;", ""},
		{"GRANT draqen_app TO draqen_system WITH SET TRUE, INHERIT FALSE;", ""},
		{"GRANT draqen_support_access TO draqen_worker WITH SET TRUE, INHERIT FALSE;", ""},
		{"GRANT draqen_security_assign TO draqen_app WITH SET TRUE, INHERIT FALSE;", ""},
	}
	for _, c := range cases {
		if got := rules(one(t, fExpand, c.sql)); got != c.want {
			t.Errorf("%s: got %q, want %q", c.sql, got, c.want)
		}
	}
}

func TestTimeoutRule(t *testing.T) {
	long := "-- +module: m\n-- +phase: expand\n-- +notx\n-- +long-running: backfill index\n-- +goose Up\n"
	for sql, want := range map[string]string{
		"SET statement_timeout = 0;": "timeout", "SET LOCAL lock_timeout TO '0';": "timeout", "SET statement_timeout = DEFAULT;": "timeout",
		"SET statement_timeout = '0s';": "timeout", "SET statement_timeout = '30s';": "", "SET lock_timeout = 3000;": "", "SET lock_timeout TO '3s';": "",
	} {
		if got := rules(one(t, fExpand, sql)); got != want {
			t.Errorf("%s: got %q, want %q", sql, got, want)
		}
	}
	got := rules(lintTree(t, map[string]string{"m/20260301000000_notx.sql": long + "SET statement_timeout = 0; CREATE INDEX CONCURRENTLY i ON t (a);"}))
	if got != "" {
		t.Errorf("zero timeout with notx and long-running marker: %q", got)
	}
	if got := rules(lintTree(t, map[string]string{"m/20260301000000_x.sql": "-- +module: m\n-- +phase: expand\n-- +long-running: x\n-- +goose Up\nSET statement_timeout = 0;"})); got != "timeout" {
		t.Errorf("zero needs notx too: %q", got)
	}
}

func TestCallsAndBodies(t *testing.T) {
	for sql, want := range map[string]string{
		`SELECT pg_catalog."set_config"('row_security','off',false);`: "unsafe-call",
		`SELECT PG_CATALOG."SET_CONFIG"('a','b',false);`:              "unsafe-call",
		`SELECT pg_sleep(100);`:                                       "unknown-call",
		`SELECT s.mystery(1);`:                                        "unknown-call",
		`CREATE FUNCTION f() RETURNS void LANGUAGE plpgsql AS $$ BEGIN PERFORM set_config('a','b',false); END $$;`: "function-body",
		`CREATE FUNCTION f() RETURNS void LANGUAGE plpgsql AS $$ BEGIN EXECUTE 'DROP TABLE t'; END $$;`:            "function-body",
		`CREATE FUNCTION f() RETURNS void LANGUAGE sql AS 'DROP TABLE t';`:                                         "function-body",
		`CREATE FUNCTION f() RETURNS int LANGUAGE sql AS $$ SELECT 1 $$; SELECT f();`:                              "",
		`INSERT INTO t (a, b) VALUES (coalesce(1, 2), now()) ON CONFLICT (a) DO NOTHING;`:                          "",
	} {
		if got := rules(one(t, fExpand, sql)); got != want {
			t.Errorf("%s: got %q, want %q", sql, got, want)
		}
	}
}

func TestPolicyForms(t *testing.T) {
	scoped := goodParent + "CREATE POLICY claim ON parents TO draqen_system USING (true);"
	for name, c := range map[string]struct{ sql, want string }{
		"scoped privileged policy":      {scoped, ""},
		"public policy with true":       {goodParent + "CREATE POLICY open ON parents USING (true);", "tenant-policy-form"},
		"or true":                       {goodParent + "CREATE POLICY open ON parents USING (workspace_id IS NULL OR true);", "tenant-policy-form"},
		"alter policy":                  {goodParent + "ALTER POLICY tenant ON parents USING (true);", "policy-alter"},
		"for select only":               {goodParent[:len(goodParent)-1] + "", ""},
		"drop policy loses coverage":    {goodParent + "DROP POLICY tenant ON parents;", "expand-drop,tenant-policy"},
		"with check differs":            {goodParent[:len(goodParent)-2] + " WITH CHECK (true);", "tenant-policy,tenant-policy-form"},
		"unique pair plus extra column": {goodParent[:len(goodParent)-1] + "", ""},
		"create table as":               {"CREATE TABLE q AS SELECT workspace_id, id FROM parents;", "tenant-unknown"},
		"inherits":                      {"CREATE TABLE q (id int) INHERITS (parents);", "tenant-unknown"},
	} {
		if got := tenant(t, c.sql); got != c.want {
			t.Errorf("%s: got %q, want %q", name, got, c.want)
		}
	}
}

func TestExistingTableConstraints(t *testing.T) {
	for sql, want := range map[string]string{
		"ALTER TABLE t ADD CONSTRAINT f FOREIGN KEY (x) REFERENCES r(id);":           "expand-constraint",
		"ALTER TABLE t ADD CONSTRAINT f FOREIGN KEY (x) REFERENCES r(id) NOT VALID;": "",
		"ALTER TABLE t ADD CONSTRAINT c CHECK (x > 0);":                              "expand-constraint",
		"ALTER TABLE t ADD CONSTRAINT u UNIQUE (x);":                                 "expand-constraint",
		"ALTER TABLE t ADD CONSTRAINT u UNIQUE USING INDEX i;":                       "",
		"ALTER TABLE t VALIDATE CONSTRAINT f;":                                       "",
		"CREATE TABLE n (a int); ALTER TABLE n ADD CONSTRAINT c CHECK (a > 0);":      "",
		"CREATE TABLE IF NOT EXISTS t (id int); CREATE INDEX i ON t (id);":           "expand-plain-index",
	} {
		if got := rules(one(t, fExpand, sql)); got != want {
			t.Errorf("%s: got %q, want %q", sql, got, want)
		}
	}
}

func TestSetConfigOnlyInSetContextAndGrantBlock(t *testing.T) {
	body := "CREATE FUNCTION %s() RETURNS void LANGUAGE plpgsql SET search_path = pg_catalog AS $f$ BEGIN PERFORM set_config('app.workspace_id', '', true); END $f$;"
	for fn, want := range map[string]string{"app.set_context": "", "app.other": "function-body"} {
		if got := rules(one(t, fExpand, strings.Replace(body, "%s", fn, 1))); got != want {
			t.Errorf("%s: got %q, want %q", fn, got, want)
		}
	}
	if got := rules(one(t, fExpand, "SELECT set_config('app.workspace_id', '', true);")); got != "unsafe-call,unknown-call" && got != "unsafe-call" && got != "unknown-call,unsafe-call" {
		t.Errorf("set_config outside a function body must stay refused: %q", got)
	}
	requireGrantBlock = true
	defer func() { requireGrantBlock = false }()
	tbl := "CREATE TABLE zz_new (id uuid PRIMARY KEY);"
	later := "m/20260101000600_t.sql"
	hdr := "-- +module: m\n-- +phase: expand\n-- +goose Up\n"
	if got := rules(lintTree(t, map[string]string{later: hdr + tbl})); !strings.Contains(got, "grant-block") {
		t.Errorf("a later migration without a grant block must be refused: %q", got)
	}
	if got := rules(lintTree(t, map[string]string{later: hdr + tbl + "REVOKE ALL ON zz_new FROM PUBLIC;"})); strings.Contains(got, "grant-block") {
		t.Errorf("a grant block must satisfy the rule: %q", got)
	}
	if got := rules(lintTree(t, map[string]string{"m/20260101000400_t.sql": hdr + tbl})); strings.Contains(got, "grant-block") {
		t.Errorf("merged files before the roles migration are not subject to the rule: %q", got)
	}
}
