package main

import (
	"strings"
	"testing"
)

const ctxSig = "(p_ws uuid, p_user uuid, p_mt text, p_at text, p_view uuid DEFAULT NULL, p_admin boolean DEFAULT false)"

func ctxFn(name, sig, gucs, local string) string {
	return "CREATE OR REPLACE FUNCTION " + name + sig + " RETURNS void LANGUAGE plpgsql SET search_path = pg_catalog AS $f$ BEGIN PERFORM set_config('" +
		gucs + "', '', " + local + "); END $f$; REVOKE ALL ON FUNCTION " + name + " FROM PUBLIC;"
}

func TestSetConfigPinnedToSetContext(t *testing.T) {
	const roles = "m/20260101000500_roles.sql"
	cases := []struct{ name, file, sql, want string }{
		{"the real function", roles, ctxFn("app.set_context", ctxSig, "app.workspace_id", "true"), ""},
		{"another name", roles, ctxFn("app.other", ctxSig, "app.workspace_id", "true"), "function-body"},
		{"overload with other arguments", roles, ctxFn("app.set_context", "()", "app.workspace_id", "true"), "function-body"},
		{"redefined in a later file", "m/20260101000700_x.sql", ctxFn("app.set_context", ctxSig, "app.workspace_id", "true"), "function-body"},
		{"session-wide false", roles, ctxFn("app.set_context", ctxSig, "app.workspace_id", "false"), "function-body"},
		{"a GUC outside the context set", roles, ctxFn("app.set_context", ctxSig, "search_path", "true"), "function-body"},
		{"forged workspace GUC name", roles, ctxFn("app.set_context", ctxSig, "app.workspace_idx", "true"), "function-body"},
	}
	for _, c := range cases {
		if got := rules(lintTree(t, map[string]string{c.file: c.sql})); got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
	if got := rules(one(t, fExpand, "SELECT set_config('app.workspace_id', '', true);")); got != "unsafe-call,unknown-call" && got != "unsafe-call" && got != "unknown-call,unsafe-call" {
		t.Errorf("set_config outside a function body must stay refused: %q", got)
	}
}

func TestGrantBlockNeedsTheObject(t *testing.T) {
	requireGrantBlock = true
	defer func() { requireGrantBlock = false }()
	hdr := "-- +module: m\n-- +phase: expand\n-- +goose Up\n"
	later := "m/20260101000600_t.sql"
	tbl := "CREATE TABLE zz_new (id uuid PRIMARY KEY);"
	fn := "CREATE FUNCTION zz_fn() RETURNS int LANGUAGE sql SET search_path = pg_catalog AS $f$ SELECT 1 $f$;"
	fn2 := "CREATE FUNCTION zz_fn2(a int) RETURNS int LANGUAGE sql SET search_path = pg_catalog AS $f$ SELECT 1 $f$;"
	fn3 := "CREATE FUNCTION zz_fn3(a text[]) RETURNS int LANGUAGE sql SET search_path = pg_catalog AS $f$ SELECT 1 $f$;"
	cases := []struct {
		name, sql string
		bad       bool
	}{
		{"no grants", tbl, true},
		{"revoke names the table", tbl + "REVOKE ALL ON zz_new FROM PUBLIC;", false},
		{"explicit ON TABLE public.", tbl + "GRANT SELECT ON TABLE public.zz_new TO draqen_app;", false},
		{"a table named like the role", tbl + "CREATE TABLE draqen_app (id int); GRANT SELECT ON jobs TO draqen_app;", true},
		{"the same name in another schema", tbl + "GRANT SELECT ON platform.zz_new TO draqen_app;", true},
		{"a column named like the table", tbl + "GRANT SELECT (zz_new) ON jobs TO draqen_app;", true},
		{"bulk grant is not explicit", tbl + "GRANT SELECT ON ALL TABLES IN SCHEMA public TO draqen_app;", true},
		{"malformed grant", tbl + "GRANT SELECT ON zz_new draqen_app;", true},
		{"function without a block", fn, true},
		{"function with a block", fn + "REVOKE ALL ON FUNCTION zz_fn() FROM PUBLIC;", false},
		{"grant on a table does not cover a function", fn + "REVOKE ALL ON zz_fn FROM PUBLIC;", true},
		{"function with only a GRANT to an intended role", fn + "GRANT EXECUTE ON FUNCTION zz_fn() TO draqen_app;", true},
		{"REVOKE from a role is not from PUBLIC", fn + "REVOKE ALL ON FUNCTION zz_fn() FROM draqen_app;", true},
		{"REVOKE GRANT OPTION FOR does not revoke EXECUTE", fn + "REVOKE GRANT OPTION FOR EXECUTE ON FUNCTION zz_fn() FROM PUBLIC;", true},
		{"REVOKE EXECUTE from PUBLIC and a role", fn + "REVOKE EXECUTE ON FUNCTION public.zz_fn() FROM PUBLIC, draqen_worker;", false},
		{"an overload is covered only by its own signature", fn2 + "REVOKE ALL ON FUNCTION zz_fn2(text) FROM PUBLIC;", true},
		{"the right overload, int spelled integer", fn2 + "REVOKE ALL PRIVILEGES ON FUNCTION zz_fn2(integer) FROM PUBLIC;", false},
		{"a signature without an argument list", fn2 + "REVOKE ALL ON FUNCTION zz_fn2 FROM PUBLIC;", true},
		{"array argument types differ", fn3 + "REVOKE ALL ON FUNCTION zz_fn3(text) FROM PUBLIC;", true},
	}
	for _, c := range cases {
		got := strings.Contains(rules(lintTree(t, map[string]string{later: hdr + c.sql})), "grant-block")
		if got != c.bad {
			t.Errorf("%s: grant-block finding = %v, want %v", c.name, got, c.bad)
		}
	}
	if got := rules(lintTree(t, map[string]string{"m/20260101000400_t.sql": hdr + tbl})); strings.Contains(got, "grant-block") {
		t.Errorf("merged files before the roles migration are not subject to the rule: %q", got)
	}
}

func TestGrantToPublicIsRefusedInLaterMigrations(t *testing.T) {
	requireGrantBlock = true
	defer func() { requireGrantBlock = false }()
	hdr := "-- +module: m\n-- +phase: expand\n-- +goose Up\n"
	got := rules(lintTree(t, map[string]string{"m/20260101000600_t.sql": hdr + "CREATE TABLE zz_p (id uuid PRIMARY KEY);\nGRANT SELECT ON zz_p TO PUBLIC;"}))
	if !strings.Contains(got, "grant-public") {
		t.Errorf("GRANT ... TO PUBLIC must be refused: %q", got)
	}
}
