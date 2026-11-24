//go:build dbtest

package roles

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5"
)

// Self-attacks as draqen_app that the second review will repeat: role switching, hostile search_path, shadowed catalog functions, PUBLIC grants.
func TestAppAttackSurface(t *testing.T) {
	e := setup(t)
	e.seed(t)
	ctx := context.Background()
	su, app := e.conn(t, "postgres", "draqen"), e.conn(t, "draqen_app", "draqen")
	var policy string
	if err := su.QueryRow(ctx, `SELECT polname FROM pg_policy WHERE polrelid = 'public.jobs'::regclass AND polroles = '{0}' LIMIT 1`).Scan(&policy); err != nil {
		t.Fatal(err)
	}
	for _, q := range appAttacks(policy) {
		if _, err := app.Exec(ctx, q); err == nil {
			t.Errorf("app succeeded with %q", q)
		} else if st := sqlState(err); st != "42501" && st != "42P01" && st != "0A000" && st != "42883" && st != "55000" && st != "58P01" && st != "42809" {
			t.Logf("app %q refused with state %s: %v", q, st, err)
		}
	}
	// GRANT ... TO PUBLIC as app reports success but grants nothing (no grant option): the catalogue proves it
	_, _ = app.Exec(ctx, `GRANT SELECT ON jobs TO PUBLIC`)
	_, _ = app.Exec(ctx, `GRANT SELECT ON outbox TO draqen_reporting`)
	_, _ = app.Exec(ctx, `GRANT EXECUTE ON FUNCTION ops.next_sync_id(int) TO PUBLIC`)
	if bad := column(t, e, `SELECT c.relname FROM pg_class c, aclexplode(c.relacl) x WHERE c.relnamespace IN ('public'::regnamespace, 'platform'::regnamespace) AND x.grantee = 0
	  UNION ALL SELECT p.proname FROM pg_proc p, aclexplode(p.proacl) x WHERE p.pronamespace IN ('ops'::regnamespace, 'app'::regnamespace, 'audit'::regnamespace) AND x.grantee = 0`); len(bad) > 0 {
		t.Errorf("PUBLIC holds privileges after the app's GRANT attempts: %v", bad)
	}
	var ok bool
	if err := su.QueryRow(ctx, `SELECT has_table_privilege('draqen_reporting', 'outbox', 'SELECT')`).Scan(&ok); err != nil || ok {
		t.Errorf("reporting can read outbox after a grant attempt by the app: %v %v", ok, err)
	}
	// a role may change its own settings (PostgreSQL has no revoke for that): not an escalation, but ops.check_roles refuses it, so the worst case
	// is a refused migration, never wider access
	if _, err := app.Exec(ctx, `ALTER ROLE draqen_app SET row_security = off`); err == nil {
		if _, err := e.conn(t, "draqen_migrate", "draqen").Exec(ctx, `SELECT ops.check_roles()`); sqlState(err) != "42501" {
			t.Errorf("check_roles must refuse the app's own row_security setting: %v", err)
		}
		if _, err := su.Exec(ctx, `ALTER ROLE draqen_app RESET row_security`); err != nil {
			t.Fatal(err)
		}
	}
	hostileSearchPath(t, su, app)
	hostileArgumentsAndDirectAuditWrites(t, app)
}

// hostileSearchPath shadows catalogue functions and tables in pg_temp and puts pg_temp first: the definer functions must still act for workspace A.
func hostileSearchPath(t *testing.T, su, app *pgx.Conn) {
	t.Helper()
	ctx := context.Background()
	// a forged GUC in a session is not a boundary (01 3.0.1) but the app has no way to widen a role with it
	tx, _ := app.Begin(ctx)
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, `SELECT app.set_context($1, NULL, 'internal', 'user')`, wsA); err != nil {
		t.Fatal(err)
	}
	// shadowed catalogue functions and a hostile search_path must not redirect the definer functions to another workspace
	for _, s := range []string{
		`CREATE FUNCTION pg_temp.current_setting(text, boolean) RETURNS text LANGUAGE sql AS $$ SELECT '` + wsB.String() + `' $$`,
		`CREATE FUNCTION pg_temp.nullif(text, text) RETURNS text LANGUAGE sql AS $$ SELECT '` + wsB.String() + `' $$`,
		`CREATE FUNCTION pg_temp.now() RETURNS timestamptz LANGUAGE sql AS $$ SELECT '1999-01-01'::timestamptz $$`,
		`CREATE TEMP TABLE workspace_sync (workspace_id uuid, last_sync_id bigint, updated_at timestamptz)`,
		`CREATE TEMP TABLE audit_log (id uuid)`,
		`SET LOCAL search_path = pg_temp, public, pg_catalog`,
	} {
		if _, err := tx.Exec(ctx, s); err != nil {
			t.Fatalf("%s: %v", s, err)
		}
	}
	var next int64
	if err := tx.QueryRow(ctx, `SELECT ops.next_sync_id(1)`).Scan(&next); err != nil || next != 1 {
		t.Fatalf("hostile search_path next_sync_id: %d %v", next, err)
	}
	if _, err := tx.Exec(ctx, `SELECT audit.write('probe.attack', 'log', 'success', NULL, NULL, '{}')`); err != nil {
		t.Fatalf("hostile search_path audit.write: %v", err)
	}
	if _, err := tx.Exec(ctx, `SELECT app.set_context($1, NULL, 'internal', 'user')`, wsA); err != nil {
		t.Fatalf("hostile search_path set_context: %v", err)
	}
	var gotWs string
	if err := tx.QueryRow(ctx, `SELECT pg_catalog.current_setting('app.workspace_id')`).Scan(&gotWs); err != nil || gotWs != wsA.String() {
		t.Fatalf("set_context under a hostile search_path left workspace %q: %v", gotWs, err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	var a, b, auditA, auditB int
	if err := su.QueryRow(ctx, `SELECT coalesce(max(last_sync_id) FILTER (WHERE workspace_id = $1), 0), coalesce(max(last_sync_id) FILTER (WHERE workspace_id = $2), 0) FROM public.workspace_sync`, wsA, wsB).Scan(&a, &b); err != nil || a != 1 || b != 0 {
		t.Errorf("sync ids after the hostile run: A=%d B=%d %v", a, b, err)
	}
	if err := su.QueryRow(ctx, `SELECT count(*) FILTER (WHERE workspace_id = $1), count(*) FILTER (WHERE workspace_id = $2) FROM public.audit_log WHERE action = 'probe.attack'`, wsA, wsB).Scan(&auditA, &auditB); err != nil || auditA != 1 || auditB != 0 {
		t.Errorf("audit rows after the hostile run: A=%d B=%d %v", auditA, auditB, err)
	}
}

// hostileArgumentsAndDirectAuditWrites checks that hostile arguments only reach validation and that direct audit inserts are refused.
func hostileArgumentsAndDirectAuditWrites(t *testing.T, app *pgx.Conn) {
	t.Helper()
	ctx := context.Background()
	// a definer function takes no argument that names a workspace; hostile arguments only reach validation
	for _, q := range []string{`SELECT audit.write(repeat('x', 100000), 'log', 'success', NULL, NULL, '{}')`, `SELECT audit.write('a', 'log', 'success', NULL, NULL, '[]')`, `SELECT ops.next_sync_id(-1)`, `SELECT ops.next_sync_id(100001)`} {
		if _, err := app.Exec(ctx, q); err == nil {
			t.Errorf("hostile argument accepted: %q", q)
		}
	}
	// direct inserts into the audit tables are forged rows: only audit.write may write them (06 12.2: INSERT through the function)
	for _, q := range []string{`INSERT INTO public.audit_log (id, workspace_id, payload_hash, actor_type, action, category) VALUES (gen_random_uuid(), '` + wsA.String() + `', '\x00', 'user', 'a', 'config')`, `INSERT INTO public.audit_payloads (id, workspace_id) VALUES (gen_random_uuid(), '` + wsA.String() + `')`} {
		tx, _ := app.Begin(ctx)
		_, _ = tx.Exec(ctx, `SELECT app.set_context($1, NULL, 'internal', 'user')`, wsA)
		if _, err := tx.Exec(ctx, q); sqlState(err) != "42501" {
			t.Errorf("app wrote an audit table directly: %q: %v", q, err)
		}
		_ = tx.Rollback(ctx)
	}
}

// appAttacks is every statement the app role must be unable to run; policy is a real policy name of jobs.
func appAttacks(policy string) []string {
	return []string{
		`SET ROLE draqen_system`, `SET ROLE draqen_definer`, `SET ROLE draqen_worker`, `SET ROLE draqen_migrate`, `SET ROLE postgres`, `SET ROLE pg_read_server_files`, `SET ROLE pg_write_server_files`,
		`SET ROLE pg_execute_server_program`, `SET ROLE draqen_bulk_import`, `SET ROLE draqen_support_access`, `SET ROLE draqen_security_override`,
		`SET SESSION AUTHORIZATION draqen_system`, `SET SESSION AUTHORIZATION postgres`,
		`ALTER ROLE draqen_app SUPERUSER`, `ALTER ROLE draqen_app BYPASSRLS`, `CREATE ROLE evil`, `GRANT draqen_system TO draqen_app`,
		`GRANT draqen_definer TO draqen_app`, `CREATE TABLE public.evil (x int)`, `CREATE TABLE ops.evil (x int)`, `CREATE TABLE audit.evil (x int)`, `CREATE TABLE app.evil (x int)`,
		`CREATE SCHEMA evil`, `CREATE FUNCTION public.evil() RETURNS int LANGUAGE sql AS 'SELECT 1'`, `CREATE FUNCTION ops.evil() RETURNS int LANGUAGE sql AS 'SELECT 1'`,
		`CREATE VIEW public.evil AS SELECT 1`, `CREATE EXTENSION pgcrypto`, `ALTER FUNCTION app.set_context(uuid, uuid, text, text, uuid, boolean) SET search_path = public`,
		`ALTER FUNCTION ops.next_sync_id(int) OWNER TO draqen_app`, `CREATE OR REPLACE FUNCTION ops.next_sync_id(int) RETURNS bigint LANGUAGE sql AS 'SELECT 1'`,
		`DROP FUNCTION ops.next_sync_id(int)`, `ALTER TABLE jobs DISABLE ROW LEVEL SECURITY`, `ALTER TABLE jobs NO FORCE ROW LEVEL SECURITY`, `DROP POLICY ` + policy + ` ON jobs`,
		`CREATE POLICY evil ON jobs USING (true)`, `ALTER TABLE jobs OWNER TO draqen_app`, `TRUNCATE jobs`, `ALTER VIEW feature_flags_effective OWNER TO draqen_app`,
		`CREATE OR REPLACE VIEW feature_flags_effective AS SELECT 'x'::text AS key`, `DROP VIEW feature_flags_effective`,
		`COPY jobs TO PROGRAM 'id'`, `COPY jobs TO '/tmp/evil'`, `SELECT pg_read_file('/etc/passwd')`, `SELECT pg_ls_dir('/')`, `SELECT pg_reload_conf()`,
		`CREATE PUBLICATION evil FOR ALL TABLES`, `CREATE TRIGGER evil BEFORE INSERT ON jobs FOR EACH ROW EXECUTE FUNCTION ops.next_sync_id()`,
		`ALTER SYSTEM SET row_security = off`, `LOAD 'x'`, `CREATE EVENT TRIGGER evil ON ddl_command_start EXECUTE FUNCTION ops.next_sync_id()`,
		`SELECT lo_import('/etc/passwd')`, `CREATE DATABASE evil`,
	}
}
