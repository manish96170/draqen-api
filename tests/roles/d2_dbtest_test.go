//go:build dbtest

package roles

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

// D2 verification on a stock PostgreSQL 16 cluster whose bootstrap principal is a non-superuser CREATEROLE role (it holds the ADMIN-only creator edge on
// every draqen role): the script runs twice, the migrations apply once the principal is declared, then an outsider and wrong attributes are refused.
func createRoleCluster(t *testing.T) (*env, *pgx.Conn) {
	t.Helper()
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
	for _, q := range []string{`ALTER DATABASE draqen SET draqen.migration_roles = 'boot'`, `GRANT CONNECT ON DATABASE draqen TO draqen_app, draqen_worker`,
		fmt.Sprintf(`ALTER ROLE draqen_app PASSWORD '%s'`, e.pw), fmt.Sprintf(`ALTER ROLE draqen_worker PASSWORD '%s'`, e.pw)} {
		if _, err := su.Exec(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	if n := e.migrateUp(t); n == 0 {
		t.Fatal("no migration applied")
	}
	return e, boot
}

func TestD2OutsiderIsRefusedOnACreateRoleClusterAfterANoOpRun(t *testing.T) {
	e, boot := createRoleCluster(t)
	ctx := context.Background()
	audit := func() error { return db.AssertRoleGraph(ctx, connQuerier{e.conn(t, "draqen_worker", "draqen")}) }
	if err := audit(); err != nil {
		t.Fatalf("the stock CREATEROLE bootstrap must pass the process-start audit: %v", err)
	}
	// the creator itself can hand out the role (it has ADMIN): that is exactly the outsider the checks must catch
	for _, q := range []string{`CREATE ROLE intruder NOLOGIN`, `GRANT draqen_definer TO intruder WITH SET TRUE, INHERIT FALSE`} {
		if _, err := boot.Exec(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := boot.Exec(ctx, e.rolesScript(t), pgx.QueryExecModeSimpleProtocol); err == nil || !strings.Contains(err.Error(), "intruder") {
		t.Fatalf("the script must refuse the outsider: %v", err)
	}
	if n := e.migrateUp(t); n != 0 {
		t.Fatalf("a rerun applied %d migrations", n)
	}
	if err := audit(); !errors.Is(err, db.ErrRoleViolation) || !strings.Contains(err.Error(), "intruder") {
		t.Fatalf("after a no-op migration run the audit must still refuse the outsider: %v", err)
	}
	if _, err := boot.Exec(ctx, `REVOKE draqen_definer FROM intruder`); err != nil {
		t.Fatal(err)
	}
	if err := audit(); err != nil {
		t.Fatalf("clean again: %v", err)
	}
}

func TestD2WrongAttributesFailTheScriptAndTheAudit(t *testing.T) {
	e, boot := createRoleCluster(t)
	ctx := context.Background()
	su := e.conn(t, "postgres", "draqen")
	for _, m := range []struct{ bad, fix string }{
		{`ALTER ROLE draqen_app CREATEROLE`, `ALTER ROLE draqen_app NOCREATEROLE`}, {`ALTER ROLE draqen_app CREATEDB`, `ALTER ROLE draqen_app NOCREATEDB`},
		{`ALTER ROLE draqen_system BYPASSRLS`, `ALTER ROLE draqen_system NOBYPASSRLS`}, {`ALTER ROLE draqen_reporting REPLICATION`, `ALTER ROLE draqen_reporting NOREPLICATION`},
		{`ALTER ROLE draqen_definer LOGIN`, `ALTER ROLE draqen_definer NOLOGIN`}, {`ALTER ROLE draqen_system INHERIT`, `ALTER ROLE draqen_system NOINHERIT`},
		{`ALTER ROLE draqen_worker INHERIT`, `ALTER ROLE draqen_worker NOINHERIT`}, {`ALTER ROLE draqen_authn NOLOGIN`, `ALTER ROLE draqen_authn LOGIN`},
		{`ALTER ROLE draqen_bulk_import LOGIN`, `ALTER ROLE draqen_bulk_import NOLOGIN`}, {`ALTER ROLE draqen_public SUPERUSER`, `ALTER ROLE draqen_public NOSUPERUSER`},
	} {
		if _, err := su.Exec(ctx, m.bad); err != nil {
			t.Fatalf("%s: %v", m.bad, err)
		}
		if _, err := boot.Exec(ctx, e.rolesScript(t), pgx.QueryExecModeSimpleProtocol); err == nil || !strings.Contains(err.Error(), "wrong attributes") {
			t.Errorf("%s: the script must refuse: %v", m.bad, err)
		}
		if n := e.migrateUp(t); n != 0 {
			t.Errorf("%s: a rerun applied %d migrations", m.bad, n)
		}
		if err := db.AssertRoleGraph(ctx, connQuerier{e.conn(t, "draqen_worker", "draqen")}); !errors.Is(err, db.ErrRoleViolation) || !strings.Contains(err.Error(), "wrong attributes") {
			t.Errorf("%s: the audit must refuse after a no-op run: %v", m.bad, err)
		}
		if _, err := su.Exec(ctx, m.fix); err != nil {
			t.Fatalf("%s: %v", m.fix, err)
		}
	}
	if _, err := boot.Exec(ctx, e.rolesScript(t), pgx.QueryExecModeSimpleProtocol); err != nil {
		t.Fatalf("restored: %v", err)
	}
}
