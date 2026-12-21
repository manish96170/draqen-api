//go:build dbtest

package roles

import (
	"context"
	"strings"
	"testing"
)

// B03: every unsafe pre-existing state is refused by the migration check (and, for roles and memberships, by the script itself on a second run).
func TestUnsafeExistingRoleStateIsRefused(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	su, mig := e.conn(t, "postgres", "draqen"), e.conn(t, "draqen_migrate", "draqen")
	if _, err := mig.Exec(ctx, `SELECT ops.check_roles()`); err != nil {
		t.Fatalf("the clean state must pass: %v", err)
	}
	if _, err := su.Exec(ctx, `CREATE ROLE extra_a NOLOGIN; CREATE ROLE extra_b NOLOGIN`); err != nil {
		t.Fatal(err)
	}
	cases := unsafeStateCases()
	for _, c := range cases {
		if _, err := su.Exec(ctx, c.bad); err != nil {
			t.Errorf("%s: cannot apply the mutation: %v", c.name, err)
			continue
		}
		_, err := mig.Exec(ctx, `SELECT ops.check_roles()`)
		if sqlState(err) != "42501" {
			t.Errorf("%s: ops.check_roles must refuse (42501), got %v", c.name, err)
		}
		if c.script == "yes" {
			if _, serr := su.Exec(ctx, e.rolesScript(t)); serr == nil || !strings.Contains(serr.Error(), "draqen_roles") {
				t.Errorf("%s: the roles script must refuse to run over this state: %v", c.name, serr)
			}
		}
		if _, err := su.Exec(ctx, c.fix); err != nil {
			t.Fatalf("%s: cannot restore: %v", c.name, err)
		}
		if _, err := mig.Exec(ctx, `SELECT ops.check_roles()`); err != nil {
			t.Fatalf("%s: state not restored: %v", c.name, err)
		}
	}
	if _, err := su.Exec(ctx, e.rolesScript(t)); err != nil {
		t.Errorf("the clean state must pass the roles script again: %v", err)
	}
}

type unsafeCase struct{ name, bad, fix, script string }

// unsafeStateCases are the pre-existing states ops.check_roles must refuse; script "yes" marks the ones the roles script refuses too.
func unsafeStateCases() []unsafeCase {
	return []unsafeCase{
		{"predefined role (server file read)", `GRANT pg_read_server_files TO draqen_app`, `REVOKE pg_read_server_files FROM draqen_app`, "yes"},
		{"predefined role on the definer", `GRANT pg_write_server_files TO draqen_definer`, `REVOKE pg_write_server_files FROM draqen_definer`, "yes"},
		{"predefined role through an intermediate role", `GRANT pg_read_all_data TO extra_a; GRANT extra_a TO draqen_system`, `REVOKE extra_a FROM draqen_system; REVOKE pg_read_all_data FROM extra_a`, "yes"},
		{"system joins app", `GRANT draqen_app TO draqen_system`, `REVOKE draqen_app FROM draqen_system`, "yes"},
		{"app joins system", `GRANT draqen_system TO draqen_app`, `REVOKE draqen_system FROM draqen_app`, "yes"},
		{"app joins definer", `GRANT draqen_definer TO draqen_app`, `REVOKE draqen_definer FROM draqen_app`, "yes"},
		{"definer joins a runtime role", `GRANT draqen_app TO draqen_definer`, `REVOKE draqen_app FROM draqen_definer`, "yes"},
		{"authn joins a mode role", `GRANT draqen_support_access TO draqen_authn`, `REVOKE draqen_support_access FROM draqen_authn`, "yes"},
		{"a foreign role joins a runtime role", `GRANT draqen_app TO extra_b`, `REVOKE draqen_app FROM extra_b`, "yes"},
		{"an allowed edge with INHERIT", `REVOKE draqen_app FROM draqen_worker; GRANT draqen_app TO draqen_worker WITH SET TRUE, INHERIT TRUE`, `REVOKE draqen_app FROM draqen_worker; GRANT draqen_app TO draqen_worker WITH SET TRUE, INHERIT FALSE, ADMIN FALSE`, "yes"},
		{"an allowed edge with ADMIN", `REVOKE draqen_bulk_import FROM draqen_worker; GRANT draqen_bulk_import TO draqen_worker WITH SET TRUE, INHERIT FALSE, ADMIN TRUE`, `REVOKE draqen_bulk_import FROM draqen_worker; GRANT draqen_bulk_import TO draqen_worker WITH SET TRUE, INHERIT FALSE, ADMIN FALSE`, "yes"},
		{"an allowed edge without SET", `REVOKE draqen_support_access FROM draqen_worker; GRANT draqen_support_access TO draqen_worker WITH SET FALSE, INHERIT FALSE`, `REVOKE draqen_support_access FROM draqen_worker; GRANT draqen_support_access TO draqen_worker WITH SET TRUE, INHERIT FALSE, ADMIN FALSE`, "yes"},
		{"a second role may SET the definer", `GRANT draqen_definer TO extra_a WITH SET TRUE, INHERIT FALSE`, `REVOKE draqen_definer FROM extra_a`, ""},
		{"rollup inherits", `ALTER ROLE draqen_rollup INHERIT`, `ALTER ROLE draqen_rollup NOINHERIT`, "yes"},
		{"rollup cannot log in", `ALTER ROLE draqen_rollup NOLOGIN`, `ALTER ROLE draqen_rollup LOGIN`, "yes"},
		{"rollup joins app", `GRANT draqen_app TO draqen_rollup`, `REVOKE draqen_app FROM draqen_rollup`, "yes"},
		{"worker joins rollup", `GRANT draqen_rollup TO draqen_worker`, `REVOKE draqen_rollup FROM draqen_worker`, "yes"},
		{"BYPASSRLS on rollup", `ALTER ROLE draqen_rollup BYPASSRLS`, `ALTER ROLE draqen_rollup NOBYPASSRLS`, "yes"},
		{"instance inherits", `ALTER ROLE draqen_instance INHERIT`, `ALTER ROLE draqen_instance NOINHERIT`, "yes"},
		{"instance cannot log in", `ALTER ROLE draqen_instance NOLOGIN`, `ALTER ROLE draqen_instance LOGIN`, "yes"},
		{"instance joins app", `GRANT draqen_app TO draqen_instance`, `REVOKE draqen_app FROM draqen_instance`, "yes"},
		{"worker joins instance", `GRANT draqen_instance TO draqen_worker`, `REVOKE draqen_instance FROM draqen_worker`, "yes"},
		{"BYPASSRLS on instance", `ALTER ROLE draqen_instance BYPASSRLS`, `ALTER ROLE draqen_instance NOBYPASSRLS`, "yes"},
		{"BYPASSRLS on a runtime role", `ALTER ROLE draqen_reporting BYPASSRLS`, `ALTER ROLE draqen_reporting NOBYPASSRLS`, "yes"},
		{"role-level SET role", `ALTER ROLE draqen_app SET role = 'draqen_definer'`, `ALTER ROLE draqen_app RESET role`, ""},
		{"role-level row_security off", `ALTER ROLE draqen_system SET row_security = off`, `ALTER ROLE draqen_system RESET row_security`, ""},
		{"CREATE on schema public for PUBLIC", `GRANT CREATE ON SCHEMA public TO PUBLIC`, `REVOKE CREATE ON SCHEMA public FROM PUBLIC`, ""},
		{"CREATE on schema ops for the app", `GRANT CREATE ON SCHEMA ops TO draqen_app`, `REVOKE CREATE ON SCHEMA ops FROM draqen_app`, ""},
		{"CREATE on the database for a runtime role", `GRANT CREATE ON DATABASE draqen TO draqen_worker`, `REVOKE CREATE ON DATABASE draqen FROM draqen_worker`, ""},
		{"default privileges to a runtime role", `ALTER DEFAULT PRIVILEGES IN SCHEMA public GRANT SELECT ON TABLES TO draqen_app`, `ALTER DEFAULT PRIVILEGES IN SCHEMA public REVOKE SELECT ON TABLES FROM draqen_app`, ""},
		{"default privileges to PUBLIC", `ALTER DEFAULT PRIVILEGES IN SCHEMA ops GRANT SELECT ON TABLES TO PUBLIC`, `ALTER DEFAULT PRIVILEGES IN SCHEMA ops REVOKE SELECT ON TABLES FROM PUBLIC`, ""},
		{"a runtime role owns a table", `CREATE TABLE public.own_me (id int); ALTER TABLE public.own_me OWNER TO draqen_app`, `DROP TABLE public.own_me`, ""},
		{"the definer owns a table", `CREATE TABLE public.def_me (id int); ALTER TABLE public.def_me OWNER TO draqen_definer`, `DROP TABLE public.def_me`, ""},
		{"a runtime role owns a function", `CREATE FUNCTION public.fn_x() RETURNS int LANGUAGE sql AS 'SELECT 1'; ALTER FUNCTION public.fn_x() OWNER TO draqen_app`, `DROP FUNCTION public.fn_x()`, ""},
	}
}
