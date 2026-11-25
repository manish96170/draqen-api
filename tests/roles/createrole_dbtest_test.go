//go:build dbtest

package roles

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

// R3-M01: the documented bootstrap by a non-superuser CREATEROLE principal on stock PG16. PostgreSQL gives the creator an ADMIN-only edge on every role it
// creates (the creator cannot revoke it): the script accepts it for that principal only, the migration and the process-start audit accept it only once the
// principal is declared in the database setting draqen.migration_roles, and nobody else is accepted.
func TestNonSuperuserCreateRoleBootstrap(t *testing.T) {
	e := startContainer(t)
	ctx := context.Background()
	su := e.conn(t, "postgres", "postgres")
	for _, q := range []string{
		fmt.Sprintf(`CREATE ROLE boot LOGIN CREATEROLE NOSUPERUSER PASSWORD '%s'`, e.pw),
		fmt.Sprintf(`CREATE ROLE draqen_migrate LOGIN PASSWORD '%s' NOSUPERUSER NOCREATEROLE`, e.pw), `CREATE DATABASE draqen OWNER draqen_migrate`,
	} {
		if _, err := su.Exec(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	boot := e.conn(t, "boot", "postgres")
	for i := 0; i < 2; i++ {
		if _, err := boot.Exec(ctx, e.rolesScript(t), pgx.QueryExecModeSimpleProtocol); err != nil {
			t.Fatalf("CREATEROLE bootstrap run %d: %v", i+1, err)
		}
	}
	var edges int
	if err := su.QueryRow(ctx, `SELECT count(*) FROM pg_auth_members m JOIN pg_roles g ON g.oid = m.roleid JOIN pg_roles u ON u.oid = m.member
	  WHERE g.rolname LIKE 'draqen\_%' AND u.rolname = 'boot' AND m.admin_option AND NOT m.set_option AND NOT m.inherit_option`).Scan(&edges); err != nil || edges != 11 {
		t.Fatalf("expected the 11 creator edges (admin only): %d %v", edges, err)
	}
	// an outsider is refused even while the creator edges are tolerated
	if _, err := su.Exec(ctx, `CREATE ROLE outsider NOLOGIN; GRANT draqen_definer TO outsider WITH SET TRUE, INHERIT FALSE`); err != nil {
		t.Fatal(err)
	}
	if _, err := boot.Exec(ctx, e.rolesScript(t), pgx.QueryExecModeSimpleProtocol); err == nil {
		t.Fatal("the script must refuse an outsider also when run by the CREATEROLE principal")
	}
	if _, err := su.Exec(ctx, `REVOKE draqen_definer FROM outsider`); err != nil {
		t.Fatal(err)
	}
	// the migration refuses the undeclared principal, then passes once it is declared
	if _, err := su.Exec(ctx, `GRANT CONNECT ON DATABASE draqen TO draqen_app`); err != nil {
		t.Fatal(err)
	}
	if _, err := su.Exec(ctx, `ALTER ROLE draqen_app PASSWORD '`+e.pw+`'`); err != nil {
		t.Fatal(err)
	}
	e.expectMigrationFailure(t, "42501")
	if _, err := su.Exec(ctx, `ALTER DATABASE draqen SET draqen.migration_roles = 'boot'`); err != nil {
		t.Fatal(err)
	}
	if n := e.migrateUp(t); n == 0 {
		t.Fatal("nothing applied after declaring the principal")
	}
	if err := db.AssertRoleGraph(ctx, connQuerier{e.conn(t, "draqen_app", "draqen")}); err != nil {
		t.Errorf("the declared principal must pass the process-start audit: %v", err)
	}
	if _, err := su.Exec(ctx, `ALTER DATABASE draqen RESET draqen.migration_roles`); err != nil {
		t.Fatal(err)
	}
	if err := db.AssertRoleGraph(ctx, connQuerier{e.conn(t, "draqen_app", "draqen")}); !errors.Is(err, db.ErrRoleViolation) {
		t.Errorf("an undeclared principal must fail the audit again: %v", err)
	}
}
