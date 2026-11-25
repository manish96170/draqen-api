//go:build dbtest

package roles

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/queue"
)

func TestQueueRoleContractAndAssertRolesOnRealRoles(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	if err := queue.CheckRoleContract(ctx, e.conn(t, "draqen_system", "draqen")); err != nil {
		t.Fatalf("the real roles must meet queue.RoleContract: %v", err)
	}
	for _, u := range []string{"draqen_app", "draqen_worker", "draqen_system"} {
		var q db.Querier = connQuerier{e.conn(t, u, "draqen")}
		if err := db.AssertRoles(ctx, q); err != nil {
			t.Fatalf("AssertRoles as %s: %v", u, err)
		}
	}
	su := e.conn(t, "postgres", "draqen")
	for _, m := range []struct{ brk, fix, want string }{
		{"GRANT SELECT (payload) ON jobs TO draqen_system", "REVOKE SELECT (payload) ON jobs FROM draqen_system", "can SELECT payload"},
		{"GRANT UPDATE (payload) ON jobs TO draqen_system", "REVOKE UPDATE (payload) ON jobs FROM draqen_system", "can UPDATE payload"},
		{"GRANT SELECT (result) ON jobs TO draqen_system", "REVOKE SELECT (result) ON jobs FROM draqen_system", "can SELECT payload or result"},
		{"REVOKE SELECT (kind) ON jobs FROM draqen_system", "GRANT SELECT (kind) ON jobs TO draqen_system", "lacks SELECT on a lifecycle column"},
		{"REVOKE UPDATE (state) ON jobs FROM draqen_system", "GRANT UPDATE (state) ON jobs TO draqen_system", "lacks UPDATE on a lifecycle column"},
		{"REVOKE UPDATE (state) ON jobs FROM draqen_app", "GRANT UPDATE (state) ON jobs TO draqen_app", "draqen_app lacks UPDATE"},
		{"REVOKE SELECT ON job_kinds FROM draqen_app", "GRANT SELECT ON job_kinds TO draqen_app", "draqen_app lacks SELECT on job_kinds"},
		{"ALTER TABLE jobs NO FORCE ROW LEVEL SECURITY", "ALTER TABLE jobs FORCE ROW LEVEL SECURITY", "ENABLE and FORCE"},
		{"DROP POLICY system_claim_read ON jobs", "CREATE POLICY system_claim_read ON jobs FOR SELECT TO draqen_system USING (true)", "no SELECT policy"},
		{"DROP POLICY system_claim_write ON jobs", "CREATE POLICY system_claim_write ON jobs FOR UPDATE TO draqen_system USING (true) WITH CHECK (true)", "no UPDATE policy"},
		{"GRANT draqen_app TO draqen_system", "REVOKE draqen_app FROM draqen_system", "member of draqen_app"},
		{"REVOKE EXECUTE ON FUNCTION ops.system_job_payload(uuid, text) FROM draqen_system", "GRANT EXECUTE ON FUNCTION ops.system_job_payload(uuid, text) TO draqen_system", "system_job_payload"},
		{"ALTER FUNCTION ops.system_job_payload(uuid, text) SECURITY INVOKER", "ALTER FUNCTION ops.system_job_payload(uuid, text) SECURITY DEFINER", "SECURITY DEFINER"},
		{"ALTER ROLE draqen_system BYPASSRLS", "ALTER ROLE draqen_system NOBYPASSRLS", "superuser or has BYPASSRLS"},
	} {
		if _, err := su.Exec(ctx, m.brk); err != nil {
			t.Fatalf("%s: %v", m.brk, err)
		}
		err := queue.CheckRoleContract(ctx, e.conn(t, "draqen_system", "draqen"))
		if _, e2 := su.Exec(ctx, m.fix); e2 != nil {
			t.Fatalf("%s: %v", m.fix, e2)
		}
		if !errors.Is(err, queue.ErrRoleContract) || !strings.Contains(err.Error(), m.want) {
			t.Errorf("%s: got %v, want a violation mentioning %q", m.brk, err, m.want)
		}
	}
	if err := queue.CheckRoleContract(ctx, e.conn(t, "draqen_system", "draqen")); err != nil {
		t.Fatalf("contract not restored: %v", err)
	}
	if _, err := su.Exec(ctx, "ALTER ROLE draqen_app BYPASSRLS"); err != nil {
		t.Fatal(err)
	}
	err := db.AssertRoles(ctx, connQuerier{e.conn(t, "draqen_app", "draqen")})
	_, _ = su.Exec(ctx, "ALTER ROLE draqen_app NOBYPASSRLS")
	if !errors.Is(err, db.ErrRoleViolation) {
		t.Fatalf("AssertRoles must refuse a BYPASSRLS app role: %v", err)
	}
}

func TestRolesScriptIsIdempotentAndMigrationIsANoOpTwice(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	su := e.conn(t, "postgres", "postgres")
	snap := func() string {
		return strings.Join(column(t, e, `SELECT r.rolname || r.rolcanlogin::text || r.rolinherit::text || r.rolbypassrls::text || coalesce(r.rolpassword, '') FROM pg_roles r WHERE rolname LIKE 'draqen\_%'
		  UNION ALL SELECT g.rolname || '>' || u.rolname || m.set_option::text || m.inherit_option::text FROM pg_auth_members m JOIN pg_roles g ON g.oid = m.roleid JOIN pg_roles u ON u.oid = m.member WHERE g.rolname LIKE 'draqen\_%'`), "|")
	}
	before := snap()
	if _, err := su.Exec(ctx, e.rolesScript(t), pgx.QueryExecModeSimpleProtocol); err != nil {
		t.Fatalf("second run of the roles script: %v", err)
	}
	if after := snap(); after != before {
		t.Fatalf("the second run changed the roles:\n%s\n%s", before, after)
	}
	if n := e.migrateUp(t); n != 0 {
		t.Fatalf("a second migration run applied %d files", n)
	}
	if v := violations(t, e); len(v) > 0 {
		t.Fatalf("%v", v)
	}
}

func TestMigrationRefusesMissingOrWrongRoles(t *testing.T) {
	e := startContainer(t)
	ctx := context.Background()
	su := e.conn(t, "postgres", "postgres")
	for _, s := range []string{`CREATE ROLE draqen_migrate LOGIN PASSWORD '` + e.pw + `' NOSUPERUSER NOCREATEROLE`, `CREATE DATABASE draqen OWNER draqen_migrate`} {
		if _, err := su.Exec(ctx, s); err != nil {
			t.Fatal(err)
		}
	}
	conn, err := pgx.Connect(ctx, e.dsn("draqen_migrate", "draqen"))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ctx)
	_ = conn
	e.expectMigrationFailure(t, "42704")
	if _, err := su.Exec(ctx, e.rolesScript(t), pgx.QueryExecModeSimpleProtocol); err != nil {
		t.Fatal(err)
	}
	// the script itself provisions the migration role's draqen_definer membership: the documented sequence works with no manual GRANT
	if n := e.migrateUp(t); n == 0 {
		t.Fatal("the documented bootstrap sequence (script, then migrations) applied nothing")
	}
}
