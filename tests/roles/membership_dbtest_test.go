//go:build dbtest

package roles

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/manish96170/draqen-api/internal/platform/migrate"
)

// The script grants draqen_definer to draqen_owner too; an owner whose membership is missing or has the wrong options is refused with the exact GRANT in the message.
func TestMigrationRoleMembershipIsExplicit(t *testing.T) {
	e := startContainer(t)
	ctx := context.Background()
	su := e.conn(t, "postgres", "postgres")
	for _, s := range []string{`CREATE ROLE draqen_owner LOGIN PASSWORD '` + e.pw + `' NOSUPERUSER NOCREATEROLE`, `CREATE DATABASE draqen OWNER draqen_owner`} {
		if _, err := su.Exec(ctx, s); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := su.Exec(ctx, e.rolesScript(t), pgx.QueryExecModeSimpleProtocol); err != nil {
		t.Fatal(err)
	}
	conn, err := migrate.Dial(ctx, e.dsn("draqen_owner", "draqen"), time.Minute, 30*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(context.WithoutCancel(ctx))
	r, err := migrate.New(migrate.NewPgStore(conn, nil), os.DirFS(root+"/db/migrations"), migrate.Options{Release: "0.0.1"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := su.Exec(ctx, `REVOKE draqen_definer FROM draqen_owner`); err != nil {
		t.Fatal(err)
	}
	if _, err := r.Up(ctx); err == nil {
		t.Fatal("a migration role with no draqen_definer membership must be refused")
	}
	for _, bad := range []string{"GRANT draqen_definer TO draqen_owner", "GRANT draqen_definer TO draqen_owner WITH SET TRUE, INHERIT FALSE, ADMIN TRUE"} {
		_, _ = su.Exec(ctx, "REVOKE draqen_definer FROM draqen_owner")
		if _, err := su.Exec(ctx, bad); err != nil {
			t.Fatal(err)
		}
		if _, err := r.Up(ctx); err == nil || !strings.Contains(err.Error(), "42501") {
			t.Errorf("%q: the migration must refuse inherited or admin membership: %v", bad, err)
		}
	}
	_, _ = su.Exec(ctx, "REVOKE draqen_definer FROM draqen_owner")
	if _, err := su.Exec(ctx, "GRANT draqen_definer TO draqen_owner WITH SET TRUE, INHERIT FALSE, ADMIN FALSE"); err != nil {
		t.Fatal(err)
	}
	if _, err := r.Up(ctx); err != nil {
		t.Fatalf("migrations after the explicit GRANT: %v", err)
	}
}

// R2-M02: a cluster that holds both accepted migration identities gets both edges from the script and the migration passes from either one.
func TestBothMigrationIdentitiesCoexist(t *testing.T) {
	e := startContainer(t)
	ctx := context.Background()
	su := e.conn(t, "postgres", "postgres")
	for _, s := range []string{
		`CREATE ROLE draqen_migrate LOGIN PASSWORD '` + e.pw + `' NOSUPERUSER NOCREATEROLE`, `CREATE ROLE draqen_owner LOGIN PASSWORD '` + e.pw + `' NOSUPERUSER NOCREATEROLE`,
		`CREATE DATABASE draqen OWNER draqen_migrate`,
	} {
		if _, err := su.Exec(ctx, s); err != nil {
			t.Fatal(err)
		}
	}
	for i := 0; i < 2; i++ {
		if _, err := su.Exec(ctx, e.rolesScript(t), pgx.QueryExecModeSimpleProtocol); err != nil {
			t.Fatalf("roles script run %d: %v", i+1, err)
		}
	}
	if n := e.migrateUp(t); n == 0 {
		t.Fatal("nothing applied")
	}
	if _, err := e.conn(t, "draqen_migrate", "draqen").Exec(ctx, `SELECT ops.check_roles()`); err != nil {
		t.Errorf("check_roles as draqen_migrate with both identities present: %v", err)
	}
	var can bool
	if err := su.QueryRow(ctx, `SELECT pg_has_role('draqen_owner', 'draqen_definer', 'SET')`).Scan(&can); err != nil || !can {
		t.Errorf("draqen_owner cannot SET draqen_definer: %v %v", can, err)
	}
	if _, err := su.Exec(ctx, `CREATE ROLE stranger NOLOGIN; GRANT draqen_definer TO stranger WITH SET TRUE, INHERIT FALSE`); err != nil {
		t.Fatal(err)
	}
	if _, err := e.conn(t, "draqen_migrate", "draqen").Exec(ctx, `SELECT ops.check_roles()`); sqlState(err) != "42501" {
		t.Errorf("an arbitrary third member of draqen_definer must still be refused: %v", err)
	}
}
